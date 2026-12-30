package sim

import "maps"

type ShotState struct {
	ID        uint32
	Serial    uint32
	Kind      Kind
	Boosted   bool
	Pos       Vec2
	Start     Vec2
	Velocity  Vec2
	KindState float32
}

const (
	localShot = 1 << 31

	maxShotsPerStep = 4
	sameShotTicks   = 6
)

type shotKey struct{ id, serial uint32 }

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
			g.lastShot = p.w.time
			gun.Pos = b.Pos
			gun.Dir = b.Dir.Rotate(Direction(g.gun.angle))
		}
	}
	for _, s := range shots {
		p.addShot(s)
	}
}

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

func (p *Predictor) TakeEnded() []ShotState {
	ended := p.ends
	p.ends = nil
	return ended
}

func (p *Predictor) TakeEvents() []Event {
	events := p.notify
	p.notify = nil
	return events
}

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
		Velocity: q.Dir.Mul(q.Speed), KindState: q.KindState(),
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
	q.setKindState(p.w, s.KindState)
	if q.turns > 0 {
		q.ignore = nil
	}
	p.w.projectiles = append(p.w.projectiles, q)
	return q
}

func (p *Predictor) fire(gun *Pickup, now float64) {
	w := p.w
	seed, time, before := w.seed, w.time, len(w.events)
	w.seed, w.time = shotSeed(gun.tank.ID, gun.tank.tank.shotSerial+1), now
	if reload, ok := w.shoot(gun); ok {
		gun.weapon.nextShot = now + float64(reload)
	}
	w.seed, w.time = seed, time
	for _, e := range w.events[before:] {
		if e.Type == EventShoot {
			p.note(e)
		}
	}
	w.events = w.events[:before]
}

func shotSeed(tank, serial uint32) uint32 {
	seed := tank*0x9e3779b1 ^ serial*0x85ebca6b
	if seed == 0 {
		return 1
	}
	return seed
}

func (p *Predictor) Reported(e Event, tick uint64) bool {
	at, ok := p.reported[shotKey{id: e.ID, serial: e.Ref}]
	return ok && max(at, tick)-min(at, tick) <= sameShotTicks
}

func (p *Predictor) note(e Event) {
	known := p.Reported(e, p.w.tick)
	p.reported[shotKey{id: e.ID, serial: e.Ref}] = p.w.tick
	if !known {
		p.notify = append(p.notify, e)
	}
}

func (p *Predictor) ForgetBefore(tick uint64) {
	maps.DeleteFunc(p.reported, func(_ shotKey, at uint64) bool { return at+2*sameShotTicks < tick })
}
