package sim

import "tzod/internal/mapfile"

type BodyFlags uint8

const (
	FlagBooster BodyFlags = 1 << iota
	FlagShield
	FlagShieldEnding
	FlagLight
	FlagFiring
	FlagShock
	FlagReady
	FlagGunFirst
)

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

	Weapon     Kind
	Aim        float32
	AimSpeed   float32
	Charge     float32
	Flags      BodyFlags
	Shots      uint16
	Reload     float64
	ShotSerial uint32
	ProjSerial uint32
}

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
			set(FlagGunFirst, t.weapon.ID > b.ID)
			s.Charge = g.charge()
			s.Shots = uint16(g.shots)
			s.ShotSerial = t.shotSerial
			s.ProjSerial = t.player.projSerial
		}
	}
	return s
}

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
		return GaussSide, 0
	case KindRipper:
		return 0, distance * strayDisk / speedDisk
	case KindZippo:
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
	case weaponSpecs[KindZippo]:
		return g.heat
	}
	length, _ := g.seriesInfo()
	return 1 - float32(g.shots%length)/float32(length)
}

type ItemState struct {
	ID      uint32
	Kind    Kind
	Pos     Vec2
	Dir     Vec2
	Visible bool
	Dropped bool
	Boosted bool
}

func (p *Pickup) State() ItemState {
	return ItemState{
		ID: p.ID, Kind: p.Kind, Pos: p.Pos, Dir: p.Dir, Visible: p.Visible(), Dropped: p.dropped,
		Boosted: p.weapon != nil && p.weapon.booster != nil,
	}
}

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

type Predictor struct {
	w       *World
	own     *Body
	player  *Player
	classes map[uint32]string
	crates  map[uint32]dynamics
	sent    map[uint32]BodyState
	pushed  map[uint32]uint64

	notify   []Event
	reported map[shotKey]uint64
	ends     []ShotState
}

func NewPredictor(m *mapfile.Map) (*Predictor, error) {
	w, err := NewWorld(m, 1)
	if err != nil {
		return nil, err
	}
	w.ghost, w.fuses = true, map[uint32]fuse{}
	crates := map[uint32]dynamics{}
	for _, b := range w.movable {
		crates[b.ID] = *b.dyn
		w.remove(b, false, nil)
	}
	for _, p := range w.pickups {
		w.killPickup(p)
	}
	w.dropGone()
	w.actors = nil
	return &Predictor{
		w: w, classes: map[uint32]string{}, crates: crates, sent: map[uint32]BodyState{}, pushed: map[uint32]uint64{}, reported: map[shotKey]uint64{},
	}, nil
}

func (p *Predictor) SetClass(player uint32, class string) { p.classes[player] = class }

func (p *Predictor) Remove(id uint32) {
	if b := p.w.bodies[id]; b != nil {
		if b == p.own {
			p.own = nil
		}
		b.tank = nil
		p.w.remove(b, false, nil)
		p.w.dropGone()
		delete(p.sent, id)
		delete(p.pushed, id)
	}
}

func (s *BodyState) sane() bool {
	const most = 1 << 22
	for _, x := range [...]float32{s.Pos.X, s.Pos.Y, s.Velocity.X, s.Velocity.Y, s.Rotation, s.Aim, s.AimSpeed} {
		if !(abs(x) < most) {
			return false
		}
	}
	return abs(s.Dir.X) < 2 && abs(s.Dir.Y) < 2
}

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
				if d, ok := p.crates[s.ID]; ok {
					b.dyn = &d
				}
			}
		}
		b.ID = s.ID
		p.w.add(b)
	}
	b.Health, b.HealthMax = s.Health, s.HealthMax
	p.place(b, s)
	if b.dyn != nil {
		p.sent[b.ID] = s
	}
	if t := b.tank; t != nil {
		t.shotSerial, t.player.projSerial = s.ShotSerial, s.ProjSerial
		if t.weapon == nil && s.Weapon != 0 || t.weapon != nil && t.weapon.Kind != s.Weapon {
			class := p.w.class(t.player.Class)
			t.weapon = nil
			if spec := weaponSpecs[s.Weapon]; spec != nil {
				spec.adjust(&class)
				gun := newRotator(0, towerSpeed, towerAccel, towerBrake)
				t.weapon = &Pickup{Kind: s.Weapon, dead: true, attached: true, tank: b, Pos: s.Pos, weapon: &weapon{spec: spec, gun: gun, muzzle: spec.muzzle}}
			}
			b.setClass(&class)
			b.Health, b.HealthMax = s.Health, s.HealthMax
		}
		if t.weapon != nil {
			g := t.weapon.weapon
			g.gun.angle, g.gun.velocity, g.ready = s.Aim, s.AimSpeed, s.Flags&FlagReady != 0
			g.shots = int(s.Shots)
			g.first = s.Flags&FlagGunFirst != 0
			if t.weapon.Kind == KindMinigun {
				g.heat = s.Charge * MinigunCooling
			} else if t.weapon.Kind == KindZippo {
				g.heat = s.Charge
			}
			if s.Flags&FlagBooster != 0 {
				if g.booster == nil {
					g.booster = &Pickup{}
				}
			} else {
				g.booster = nil
			}
		}
	}
}

func (p *Predictor) Own(id uint32) bool {
	p.own = p.w.bodies[id]
	if p.own != nil && p.own.tank == nil {
		p.own = nil
	}
	if p.own == nil {
		return false
	}
	p.player = p.own.tank.player
	return true
}

func (p *Predictor) State() (BodyState, bool) {
	if p.own == nil {
		return BodyState{}, false
	}
	s := p.own.State()
	if gun := p.own.tank.weapon; gun != nil {
		if _, ok := gun.weapon.magazine(); ok {
			s.Charge = gun.weapon.magazineLeft(p.w.time)
		}
	}
	return s, true
}

func (p *Predictor) Body(id uint32) (BodyState, bool) {
	b := p.w.bodies[id]
	if b == nil {
		return BodyState{}, false
	}
	return b.State(), true
}

func (p *Predictor) Spinup() float32 {
	if p.own == nil {
		return 0
	}
	return p.own.dyn.spinup()
}

func (p *Predictor) Blocked() bool {
	b := p.own
	if b == nil {
		return false
	}
	seen, _, _ := p.w.traceNearest(b, b.Pos, b.Dir.Mul(b.radius()))
	return seen != nil
}
