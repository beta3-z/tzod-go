package sim

import "tzod/internal/mapfile"

// BodyFlags are the visible properties of a tank or a turret.
type BodyFlags uint8

const (
	FlagBooster BodyFlags = 1 << iota
	FlagShield
	FlagShieldEnding
	FlagLight
	FlagFiring
	FlagShock
	FlagReady // ram: can fire
)

// BodyState is what others need to know about a body.
type BodyState struct {
	ID        uint32
	Kind      Kind
	PlayerID  uint32
	Pos       Vec2
	Dir       Vec2
	Velocity  Vec2
	Rotation  float32
	Health    float32
	HealthMax float32
	Corner    uint8

	Weapon   Kind    // of a tank
	Aim      float32 // gun angle: relative for a tank, absolute for a turret
	AimSpeed float32
	Charge   float32 // ammo, fuel or heat of the weapon; how much a turret is open
	Flags    BodyFlags
}

// State returns the current state.
func (b *Body) State() BodyState {
	s := BodyState{
		ID: b.ID, Kind: b.Kind, Pos: b.Pos, Dir: b.Dir,
		Health: b.Health, HealthMax: b.HealthMax, Corner: uint8(b.Corner),
	}
	s.Velocity, s.Rotation = b.Velocity()
	set := func(f BodyFlags, on bool) {
		if on {
			s.Flags |= f
		}
	}
	if b.turret != nil {
		var firing bool
		s.Aim, s.Charge, firing = b.Turret()
		s.AimSpeed = b.turret.gun.velocity
		set(FlagFiring, firing)
	}
	if t := b.tank; t != nil {
		s.PlayerID = t.player.ID
		set(FlagLight, t.control.Light)
		set(FlagShock, t.shocks > 0)
		if t.shield != nil {
			set(FlagShield, true)
			set(FlagShieldEnding, t.shield.blinking)
		}
		if t.weapon != nil {
			g := t.weapon.weapon
			s.Weapon, s.Aim, s.AimSpeed = t.weapon.Kind, g.gun.angle, g.gun.velocity
			set(FlagBooster, g.booster != nil)
			set(FlagFiring, g.trigger && (t.weapon.Kind != KindRam || g.ready))
			set(FlagReady, g.ready)
			s.Charge = g.charge()
		}
	}
	return s
}

// Spread returns how far from the line of the gun its shots can be at the given
// distance: because of the place of the barrels and because of the random angle.
func (s BodyState) Spread(distance float32) (side, stray float32) {
	switch s.Weapon {
	case KindMinigun:
		return 0, distance * spreadMinigun * s.Charge
	case KindRockets:
		return rocketRack / 2, distance * spreadRocket
	case KindAutoCannon:
		if s.Flags&FlagBooster != 0 {
			return autoCannonSide, 0
		}
		return autoCannonSide, distance * spreadAutoCannon
	case KindCannon:
		return 0, distance * strayTankBullet / speedTankBullet
	case KindPlasma:
		return 0, distance * strayPlasma / speedPlasma
	case KindGauss:
		return gaussSide, 0
	case KindRipper:
		return 0, distance * strayDisk / speedDisk
	case KindZippo:
		// Sparks turn a little all the time. Few of them go further than two
		// standard deviations of such a walk.
		return 0, 2 * distance * spreadSpark / 3 * sqrt(distance/sparkTrail)
	}
	return 0, 0
}

func (g *weapon) charge() float32 {
	switch g.spec {
	case weaponSpecs[KindRam]:
		return g.fuel
	case weaponSpecs[KindMinigun]:
		return g.heat / MinigunCooling
	}
	length, _ := g.seriesInfo()
	return 1 - float32(g.shots%length)/float32(length)
}

// ItemState is what others need to know about an item on the ground.
type ItemState struct {
	ID      uint32
	Kind    Kind
	Pos     Vec2
	Dir     Vec2
	Visible bool
	Dropped bool // lies where a tank has been destroyed
	Boosted bool
}

// State returns the current state.
func (p *Pickup) State() ItemState {
	return ItemState{
		ID: p.ID, Kind: p.Kind, Pos: p.Pos, Dir: p.Dir, Visible: p.Visible(), Dropped: p.dropped,
		Boosted: p.weapon != nil && p.weapon.booster != nil,
	}
}

// TakeTouched returns static bodies that scripts have added or changed since
// the previous call.
func (w *World) TakeTouched() []*Body {
	if len(w.touched) == 0 {
		return nil
	}
	var list []*Body
	for id := range w.touched {
		list = append(list, w.bodies[id])
	}
	clear(w.touched)
	return list
}

func (w *World) touch(b *Body) { w.touched[b.ID] = struct{}{} }

// Predictor repeats the movement of one tank on the client, so that the player
// does not wait for the server. It uses the same physics as the server.
type Predictor struct {
	w       *World
	own     *Body
	classes map[uint32]string // by player ID
}

// NewPredictor prepares prediction on the given map.
func NewPredictor(m *mapfile.Map) (*Predictor, error) {
	w, err := NewWorld(m, 1)
	if err != nil {
		return nil, err
	}
	w.ghost = true
	for _, b := range w.movable {
		w.remove(b, false, nil) // they come from the server
	}
	for _, p := range w.pickups {
		w.killPickup(p)
	}
	w.dropGone()
	w.actors = nil
	return &Predictor{w: w, classes: map[uint32]string{}}, nil
}

// SetClass tells the class of the tank of a player.
func (p *Predictor) SetClass(player uint32, class string) { p.classes[player] = class }

// Remove deletes a body.
func (p *Predictor) Remove(id uint32) {
	if b := p.w.bodies[id]; b != nil {
		if b == p.own {
			p.own = nil
		}
		b.tank = nil // nobody respawns here
		p.w.remove(b, false, nil)
		p.w.dropGone()
	}
}

// sane reports whether the physics can work with the state. Servers of
// strangers may send anything.
func (s *BodyState) sane() bool {
	const most = 1 << 22
	for _, x := range [...]float32{s.Pos.X, s.Pos.Y, s.Velocity.X, s.Velocity.Y, s.Rotation, s.Aim, s.AimSpeed} {
		if !(abs(x) < most) { // or it is not a number
			return false
		}
	}
	return abs(s.Dir.X) < 2 && abs(s.Dir.Y) < 2
}

// Set moves a body to the state received from the server.
func (p *Predictor) Set(s BodyState) {
	if !s.sane() {
		return
	}
	b := p.w.bodies[s.ID]
	if b == nil {
		if s.Kind == KindTank {
			class := p.classes[s.PlayerID]
			b = newTank(&Player{ID: s.PlayerID, Class: class, left: true}, p.w.class(class), s.Pos)
		} else {
			b = newBody(s.Kind, s.Pos)
			b.Corner = int(s.Corner) % 5
			if s.Kind == KindCrate {
				b.dyn = &dynamics{invMass: 5, invInertia: 5.0 * 3 / 512, percussion: 1, fragility: 1, dryX: 400, dryY: 400, dryW: 40}
			}
		}
		b.ID = s.ID
		p.w.add(b)
	}
	p.w.moveTo(b, s.Pos)
	b.Dir, b.Health, b.HealthMax = s.Dir, s.Health, s.HealthMax
	if b.dyn != nil {
		b.dyn.lv, b.dyn.av = s.Velocity, s.Rotation
		b.dyn.force, b.dyn.torque = Vec2{}, 0
	}
	if t := b.tank; t != nil {
		if t.weapon == nil && s.Weapon != 0 || t.weapon != nil && t.weapon.Kind != s.Weapon {
			class := p.w.class(t.player.Class)
			t.weapon = nil
			if spec := weaponSpecs[s.Weapon]; spec != nil {
				spec.adjust(&class)
				gun := newRotator(0, towerSpeed, towerAccel, towerBrake)
				t.weapon = &Pickup{Kind: s.Weapon, dead: true, attached: true, tank: b, weapon: &weapon{spec: spec, gun: gun}}
			}
			b.setClass(&class)
			b.Health, b.HealthMax = s.Health, s.HealthMax
		}
		if t.weapon != nil {
			g := t.weapon.weapon
			g.gun.angle, g.gun.velocity, g.ready = s.Aim, s.AimSpeed, s.Flags&FlagReady != 0
		}
	}
}

// Own chooses the tank to predict and returns false if there is none.
func (p *Predictor) Own(id uint32) bool {
	p.own = p.w.bodies[id]
	if p.own != nil && p.own.tank == nil {
		p.own = nil
	}
	return p.own != nil
}

// Step moves the chosen tank for one tick.
func (p *Predictor) Step(c Control) {
	b := p.own
	if b == nil {
		return
	}
	c = c.sanitize()
	b.tank.control = c
	b.drive()
	p.w.moveBody(b, Step)
	if gun := b.tank.weapon; gun != nil {
		gun.Dir = b.Dir.Rotate(Direction(gun.weapon.gun.angle))
		if gun.Kind == KindRam {
			p.w.pull(gun, c.Attack)
		}
		r := &gun.weapon.gun
		r.step(Step)
		if c.RotateWeapon {
			r.rotateTo(c.WeaponAngle)
		} else {
			r.stop()
		}
	}
	p.w.resolveContacts()
	p.w.events = nil
}

// State returns the predicted state of the chosen tank.
func (p *Predictor) State() (BodyState, bool) {
	if p.own == nil {
		return BodyState{}, false
	}
	return p.own.State(), true
}

// Spinup returns the angle that the chosen tank will still turn by itself.
// Controls that aim at a point of the world must take it into account.
func (p *Predictor) Spinup() float32 {
	if p.own == nil {
		return 0
	}
	return p.own.dyn.spinup()
}

// Blocked reports whether something is right in front of the chosen tank.
func (p *Predictor) Blocked() bool {
	b := p.own
	if b == nil {
		return false
	}
	seen, _, _ := p.w.traceNearest(b, b.Pos, b.Dir.Mul(b.radius()))
	return seen != nil
}
