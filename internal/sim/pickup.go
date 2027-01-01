package sim

import (
	"math"
	"slices"
)

const (
	pickupRadius   = 8
	shieldTime     = 20
	shieldBlink    = 2
	boosterTime    = 20
	shockDelay     = 1.5
	shockFade      = 0.2
	shockDamage    = 1000
	shockRange     = 20 * BlockSize
	weaponStayTime = 15
)

type Pickup struct {
	ID   uint32
	Kind Kind
	Name string
	Pos  Vec2
	Dir  Vec2

	OnPickup string

	visible     bool
	attached    bool
	blinking    bool
	defaultItem bool
	dropped     bool
	changedAt   float64
	respawnTime float32
	respawnPos  Vec2

	tank     *Body
	boosted  *Pickup
	weapon   *weapon
	charging bool

	cell int
	dead bool
}

func (p *Pickup) Visible() bool { return p.visible && !p.attached }

func (p *Pickup) Blinking() bool { return p.blinking }

func (p *Pickup) gone() bool { return p.dead }

var itemRespawnTime = map[Kind]float32{
	KindHealth: 15, KindMine: 15, KindShield: 30, KindShock: 15, KindBooster: 30,
}

func (w *World) newPickup(id uint32, kind Kind, pos Vec2) *Pickup {
	p := &Pickup{ID: id, Kind: kind, Pos: pos, Dir: Vec2{1, 0}, respawnPos: pos, visible: true}
	if spec := weaponSpecs[kind]; spec != nil {
		p.respawnTime = 6
		p.weapon = &weapon{spec: spec, lastShot: math.Inf(-1), detachedAt: math.Inf(-1), stay: weaponStayTime, muzzle: spec.muzzle}
	} else {
		p.respawnTime = itemRespawnTime[kind]
	}
	return p
}

func (w *World) addPickup(p *Pickup) *Pickup {
	w.pickups[p.ID] = p
	p.cell = w.cellAt(p.Pos)
	w.itemCells[p.cell] = append(w.itemCells[p.cell], p)
	if p.Kind != KindHealth && p.Kind != KindMine {
		w.actors = append(w.actors, p)
	}
	return p
}

func (w *World) movePickup(p *Pickup, pos Vec2) {
	if p.weapon != nil && p.weapon.booster != nil {
		w.movePickup(p.weapon.booster, pos)
	}
	p.Pos = pos
	if cell := w.cellAt(pos); cell != p.cell {
		w.itemCells[p.cell] = remove(w.itemCells[p.cell], p)
		p.cell = cell
		w.itemCells[cell] = append(w.itemCells[cell], p)
	}
}

func remove[T comparable](list []T, x T) []T {
	i := slices.Index(list, x)
	return slices.Delete(list, i, i+1)
}

func (w *World) takeItems(b *Body) {
	for _, cell := range w.cellsAround(b.Pos) {
		if len(w.itemCells[cell]) == 0 {
			continue
		}
		for _, p := range slices.Backward(slices.Clone(w.itemCells[cell])) {
			if p.dead || !p.Visible() || !b.tank.control.Pickup && !p.wantedBy(b) {
				continue
			}
			if r := b.radius() + pickupRadius; b.Pos.Sub(p.Pos).Sqr() < r*r {
				w.attach(p, b)
				if b.dead {
					return
				}
			}
		}
	}
}

func (p *Pickup) wantedBy(b *Body) bool { return p.weapon == nil || b.tank.weapon == nil }

func (w *World) attach(p *Pickup, b *Body) {
	p.changedAt = w.time
	p.attached = true
	w.movePickup(p, b.Pos)
	if !p.defaultItem {
		w.emit(Event{Type: EventPickup, Kind: p.Kind, ID: p.ID, Body: b.ID, Pos: p.Pos})
	}
	w.listener.OnPickup(p, b)
	if b.dead || p.dead || !p.attached {
		return
	}
	switch p.Kind {
	case KindHealth:
		b.Health = b.HealthMax
		w.disappear(p)
	case KindMine:
		w.explode(KindExplosionStandard, p.Pos, nil, 0)
		w.killPickup(p)
	case KindShield:
		p.tank = b
		if old := b.tank.shield; old != nil {
			w.disappear(old)
		}
		b.tank.shield = p
	case KindShock:
		p.tank, p.charging = b, true
		b.tank.shocks++
	case KindBooster:
		weapon := b.tank.weapon
		if weapon == nil {
			w.disappear(p)
			return
		}
		if old := weapon.weapon.booster; old != nil {
			w.disappear(old)
		}
		p.boosted = weapon
		w.setBooster(weapon, p)
	default:
		w.attachWeapon(p, b)
	}
}

func (w *World) detach(p *Pickup) {
	switch {
	case p.weapon != nil:
		w.detachWeapon(p)
	case p.Kind == KindShield:
		p.tank.tank.shield = nil
		p.tank, p.blinking = nil, false
	case p.Kind == KindShock:
		if p.tank != nil {
			p.tank.tank.shocks--
		}
		p.tank, p.charging = nil, false
	case p.Kind == KindBooster && p.boosted != nil:
		w.setBooster(p.boosted, nil)
		p.boosted = nil
	}
	p.attached = false
}

func (w *World) disappear(p *Pickup) {
	if p.dead {
		return
	}
	if p.weapon != nil && p.weapon.booster != nil {
		w.disappear(p.weapon.booster)
	}
	if !p.defaultItem {
		w.emit(Event{Type: EventItemGone, Kind: p.Kind, ID: p.ID, Pos: p.Pos})
	}
	if p.attached {
		w.detach(p)
	}
	p.visible = false
	p.changedAt = w.time
	if p.defaultItem {
		w.killPickup(p)
		return
	}
	w.movePickup(p, p.respawnPos)
	w.after(p.respawnTime, func() {
		if p.dead || p.attached {
			return
		}
		p.dropped, p.visible = false, true
		w.emit(Event{Type: EventItemBack, Kind: p.Kind, ID: p.ID, Pos: p.Pos})
	})
}

func (w *World) killPickup(p *Pickup) {
	if p.dead {
		return
	}
	if p.weapon != nil && p.weapon.booster != nil {
		w.disappear(p.weapon.booster)
	}
	if p.attached {
		w.detach(p)
	}
	p.dead = true
	w.forget(p.Name)
	w.itemCells[p.cell] = remove(w.itemCells[p.cell], p)
	delete(w.pickups, p.ID)
	w.removed = append(w.removed, Removed{ID: p.ID, Kind: p.Kind, Pos: p.Pos})
}

func (p *Pickup) step(w *World, dt float32) {
	if p.weapon != nil {
		w.stepWeapon(p, dt)
		return
	}
	if !p.attached {
		return
	}
	age := w.time - p.changedAt
	switch p.Kind {
	case KindShield:
		if age+shieldBlink > shieldTime {
			if !p.blinking {
				p.blinking = true
				w.emit(Event{Type: EventShieldExpiring, ID: p.tank.ID, Pos: p.Pos})
			}
			if age > shieldTime {
				w.disappear(p)
			}
		}
	case KindBooster:
		if age > boosterTime {
			w.disappear(p)
		}
	case KindShock:
		w.stepShock(p, age)
	}
}

func (w *World) stepShock(p *Pickup, age float64) {
	if !p.tank.dead {
		w.movePickup(p, p.tank.Pos)
	}
	switch {
	case p.tank.dead:
		w.disappear(p)
	case !p.charging:
		if age > shockDelay+shockFade {
			w.disappear(p)
		}
	case age >= shockDelay:
		owner := p.tank
		target := w.shockTarget(p, owner)
		if target == nil {
			w.disappear(p)
			w.damage(owner, damage{amount: shockDamage, hit: owner.Pos, by: owner.tank.player})
			return
		}
		p.charging = false
		w.emit(Event{Type: EventShock, ID: owner.ID, Body: target.ID, Pos: p.Pos, Dir: target.Pos})
		w.damage(target, damage{amount: shockDamage, hit: target.Pos, by: owner.tank.player})
	}
}

func (w *World) shockTarget(p *Pickup, owner *Body) *Body {
	var best *Body
	reach := float32(shockRange)
	for _, b := range slices.Backward(w.tanks) {
		if b == owner || b.dead {
			continue
		}
		if d := p.Pos.Sub(b.Pos).Len(); d < reach {
			if seen, _, _ := w.traceNearest(p.tank, p.Pos, b.Pos.Sub(p.Pos)); seen == b {
				best, reach = b, d
			}
		}
	}
	return best
}
