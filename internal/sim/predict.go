package sim

// ShotState is a projectile that a client predicts for its own tank.
type ShotState struct {
	ID       uint32
	Serial   uint32
	Kind     Kind
	Boosted  bool
	Pos      Vec2
	Start    Vec2
	Velocity Vec2
	Aux      float32
}

const (
	localShot = 1 << 31 // IDs of the own shots

	// No weapon shoots so often. The limit matters when a server sends times
	// so large that adding a reload does not change them.
	maxShotsPerStep = 4
)

type shotKey struct {
	id     uint32
	kind   Kind
	serial uint32
}

// Sync resets the prediction to the state of the server after the given tick.
// The client then steps the predictor through the inputs that the server has
// not confirmed yet. Shots are the projectiles of the own tank at that tick.
func (p *Predictor) Sync(tick uint64, shots []ShotState, trigger bool, reload float32) {
	p.w.tick = tick
	p.w.time = float64(tick) * float64(Step)
	p.w.projectiles = nil
	p.w.events = nil
	p.notify = nil
	p.ends = nil
	if b := p.own; b != nil {
		if gun := b.tank.weapon; gun != nil {
			g := gun.weapon
			g.loading = nil
			g.trigger = trigger
			g.nextShot = 0
			if reload > 0 {
				g.nextShot = p.w.time + float64(reload)
			}
			if gun.Kind == KindMinigun || gun.Kind == KindZippo {
				g.lastShot = p.w.time
				if reload > 0 {
					g.lastShot += float64(reload) - float64(g.spec.reload(g.booster != nil))
				}
			}
			gun.Pos = b.Pos
			gun.Dir = b.Dir.Rotate(Direction(g.gun.angle))
		}
	}
	for _, s := range shots {
		p.addShot(s)
	}
}

// Shots returns the own projectiles at the predicted moment.
func (p *Predictor) Shots() []ShotState {
	shots := make([]ShotState, 0, len(p.w.projectiles))
	for _, q := range p.w.projectiles {
		if q.dead {
			continue
		}
		shots = append(shots, shotState(q))
	}
	return shots
}

// TakeEnded returns the projectiles that have ended since the last call, with
// the point where they stopped. The client draws their trails up to that point.
func (p *Predictor) TakeEnded() []ShotState {
	ended := p.ends
	p.ends = nil
	return ended
}

// TakeEvents returns the firing events that the prediction has not reported
// yet. Replaying the same ticks after a correction does not report them again.
func (p *Predictor) TakeEvents() []Event {
	events := p.notify
	p.notify = nil
	return events
}

// Step moves the chosen tank and its shots for one tick. Without a tank only
// the shots move.
func (p *Predictor) Step(c Control) {
	p.w.tick++
	p.w.time = float64(p.w.tick) * float64(Step)
	p.ends = nil
	b := p.own
	if b == nil {
		p.stepShots()
		p.w.events = nil
		return
	}
	c = c.sanitize()
	b.tank.control = c

	gun := b.tank.weapon
	if gun != nil && gun.Kind != KindRam {
		g := gun.weapon
		for range maxShotsPerStep {
			if g.nextShot == 0 || p.w.time <= g.nextShot {
				break
			}
			at := g.nextShot
			g.nextShot = 0
			p.fire(gun, at)
		}
	}
	p.stepShots()
	if gun != nil && gun.Kind == KindZippo && gun.weapon.booster != nil {
		p.w.burnAround(gun, Step)
	}

	b.drive()
	p.w.moveBody(b, Step)
	if gun != nil {
		gun.Pos = b.Pos
		r := &gun.weapon.gun
		switch gun.Kind {
		case KindRam:
			gun.Dir = b.Dir.Rotate(Direction(r.angle))
			p.w.pull(gun, c.Attack)
			r.step(Step)
			if c.RotateWeapon {
				r.rotateTo(c.WeaponAngle)
			} else {
				r.stop()
			}
		default:
			r.step(Step)
			if c.RotateWeapon {
				r.rotateTo(c.WeaponAngle)
			} else {
				r.stop()
			}
			gun.Dir = b.Dir.Rotate(Direction(r.angle))
			g := gun.weapon
			g.trigger = c.Attack
			if g.nextShot == 0 && g.trigger {
				p.fire(gun, p.w.time)
			}
		}
	}
	p.w.resolveContacts()
	p.w.events = nil
}

func shotState(q *Projectile) ShotState {
	return ShotState{
		ID: q.ID, Serial: q.serial, Kind: q.Kind, Boosted: q.Boosted, Pos: q.Pos, Start: q.start,
		Velocity: q.Dir.Mul(q.Speed), Aux: q.Aux(),
	}
}

func (p *Predictor) stepShots() {
	n := len(p.w.projectiles)
	live := p.w.projectiles[:0]
	for _, q := range p.w.projectiles[:n] {
		if q.dead {
			continue
		}
		q.step(p.w, Step)
		if q.dead {
			p.ends = append(p.ends, shotState(q))
			continue
		}
		live = append(live, q)
	}
	// Projectiles that appear during the step, such as shards of a disk, wait
	// for the next tick, as do new actors of the server.
	for _, q := range p.w.projectiles[n:] {
		if !q.dead {
			live = append(live, q)
		}
	}
	p.w.projectiles = live
}

func (p *Predictor) addShot(s ShotState) *Projectile {
	q := &Projectile{
		ID: s.ID, serial: s.Serial, Kind: s.Kind, Pos: s.Pos, start: s.Start,
		Dir: s.Velocity.Norm(), Speed: s.Velocity.Len(),
		Boosted: s.Boosted, owner: p.player, ignore: p.own, life: 1, power: damageGauss,
	}
	if s.Serial != 0 {
		q.ID = ShotID(s.Serial)
	}
	q.setAux(p.w, s.Aux)
	if q.turns > 0 {
		q.ignore = nil // a disk that comes back hits its own tank
	}
	p.w.projectiles = append(p.w.projectiles, q)
	return q
}

// fire repeats the work of World.loaded without timers of the server. now is
// the moment of the shot: the time of the timer or the current tick.
func (p *Predictor) fire(pick *Pickup, now float64) {
	g := pick.weapon
	if g.spec.shoot == nil {
		return
	}
	boosted := g.booster != nil
	length, seriesReload := g.seriesInfo()
	if g.shots >= length {
		g.shots = 0
	}
	if !g.trigger && !(g.shots > 0 && g.spec.keepOn != nil && g.spec.keepOn(boosted)) {
		return
	}
	pick.tank.tank.shotSerial++
	serial := pick.tank.tank.shotSerial
	p.note(Event{Type: EventShoot, Kind: pick.Kind, Flag: boosted, ID: pick.tank.ID, Ref: serial, Value: float32(g.shots), Pos: pick.Pos, Dir: pick.Dir})
	before := len(p.w.projectiles)
	seed := p.w.seed
	p.w.seed = shotSeed(pick.tank.ID, serial)
	time := p.w.time
	p.w.time = now
	g.spec.shoot(p.w, pick, pick.tank, pick.Dir, boosted)
	p.w.time = time
	p.w.seed = seed
	for _, q := range p.w.projectiles[before:] {
		if q.Kind == KindDisk {
			q.bounces = 9
			if q.Boosted {
				q.bounces = 15
			}
		}
	}
	g.shots++
	reload := seriesReload
	if g.shots >= length {
		reload = g.spec.reload(boosted)
	}
	g.nextShot = now + float64(reload)
	g.lastShot = now
}

func shotSeed(tank, serial uint32) uint32 {
	seed := tank*0x9e3779b1 ^ serial*0x85ebca6b
	if seed == 0 {
		return 1
	}
	return seed
}

func (p *Predictor) Reported(e Event) bool {
	_, ok := p.seenKey[shotKey{id: e.ID, kind: e.Kind, serial: e.Ref}]
	return ok
}

func (p *Predictor) note(e Event) {
	if p.Reported(e) {
		return
	}
	p.seenKey[shotKey{id: e.ID, kind: e.Kind, serial: e.Ref}] = p.w.tick
	p.notify = append(p.notify, e)
	if len(p.seenKey) > 512 {
		for k, tick := range p.seenKey {
			if tick+600 < p.w.tick {
				delete(p.seenKey, k)
			}
		}
	}
}
