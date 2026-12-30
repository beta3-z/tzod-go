package sim

import (
	"maps"
	"slices"
)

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

type shotKey struct {
	event      EventType
	id, serial uint32
}

func keyOf(e Event) shotKey { return shotKey{event: e.Type, id: e.ID, serial: e.Shot} }

func (p *Predictor) Sync(tick uint64, shots []ShotState, applied Control, reload float64) {
	p.w.tick = tick
	p.w.time = float64(tick) * tickSeconds
	p.w.projectiles = nil
	p.w.events = nil
	p.notify = nil
	p.ends = nil
	p.restoreOthers()
	p.dropFuses(shots)
	if b := p.own; b != nil {
		if gun := b.tank.weapon; gun != nil {
			g := gun.weapon
			g.loading = nil
			g.trigger = applied.Attack
			g.gun.aim(applied)
			g.nextShot = 0
			if reload > 0 {
				g.nextShot = p.w.time + reload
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

func (p *Predictor) dropFuses(flying []ShotState) {
	maps.DeleteFunc(p.w.fuses, func(serial uint32, f fuse) bool {
		notFired := p.player == nil || serial > p.player.projSerial
		return notFired || f.at < p.w.time || slices.ContainsFunc(flying, func(s ShotState) bool { return s.Serial == serial })
	})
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
	p.w.time = float64(p.w.tick) * tickSeconds
	p.ends = nil
	p.w.burnFuses()
	b := p.own
	if b == nil {
		p.stepShots()
		p.moveOthers(0, true)
		p.notePushed()
		p.w.resolveContacts()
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

	turnGun := func() {
		gun.weapon.gun.step(Step)
		gun.weapon.gun.aim(c)
		gun.Dir = b.Dir.Rotate(Direction(gun.weapon.gun.angle))
	}
	gunFirst := gun != nil && gun.Kind != KindRam && gun.weapon.first
	if gunFirst {
		turnGun()
	}
	p.moveOthers(b.ID, true)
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
			r.aim(c)
		default:
			g := gun.weapon
			g.trigger = c.Attack
			if c.Reload {
				p.reloadEarly(gun)
			}
			if g.nextShot == 0 && g.trigger {
				p.fire(gun, p.w.time)
			}
			if !gunFirst {
				turnGun()
			}
		}
	}
	p.moveOthers(b.ID, false)
	p.notePushed()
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

func (p *Predictor) fire(gun *Pickup, now float64) { p.load(gun, now, p.w.shoot) }

func (p *Predictor) reloadEarly(gun *Pickup) { p.load(gun, p.w.time, p.w.startReload) }

func (p *Predictor) load(gun *Pickup, now float64, use func(*Pickup) (float32, bool)) {
	w := p.w
	time, before := w.time, len(w.events)
	w.time = now
	if reload, ok := use(gun); ok {
		gun.weapon.nextShot = now + float64(reload)
	}
	w.time = time
	for _, e := range w.events[before:] {
		if e.Type == EventShoot || e.Type == EventReload {
			p.note(e)
		}
	}
	w.events = w.events[:before]
}

func (p *Predictor) Reported(e Event, tick uint64) bool {
	at, ok := p.reported[keyOf(e)]
	return ok && max(at, tick)-min(at, tick) <= sameShotTicks
}

func (p *Predictor) note(e Event) {
	known := p.Reported(e, p.w.tick)
	p.reported[keyOf(e)] = p.w.tick
	if !known {
		p.notify = append(p.notify, e)
	}
}

func (p *Predictor) ForgetBefore(tick uint64) {
	maps.DeleteFunc(p.pushed, func(_ uint32, at uint64) bool { return at < tick })
	maps.DeleteFunc(p.reported, func(_ shotKey, at uint64) bool { return at+2*sameShotTicks < tick })
}
