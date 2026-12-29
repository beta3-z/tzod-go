package sim

import (
	"math"
	"slices"
)

const (
	pickupRadius   = 8
	shieldTime     = 20
	shieldBlink    = 2 // seconds before the end
	boosterTime    = 20
	shockDelay     = 1.5
	shockFade      = 0.2
	shockRange     = 20 * BlockSize
	weaponStayTime = 15
)

// Pickup is an item or a weapon. It lies on the ground until a tank takes it.
type Pickup struct {
	ID   uint32
	Kind Kind
	Name string
	Pos  Vec2
	Dir  Vec2

	// OnPickup is a script to run when a tank takes the item.
	OnPickup string

	visible     bool
	attached    bool
	blinking    bool
	defaultItem bool // comes with a new tank and never respawns
	dropped     bool // its tank was destroyed, so it will not stay here long
	changedAt   float64
	respawnTime float32
	respawnPos  Vec2

	tank     *Body   // carrier of a weapon, shield or shock
	boosted  *Pickup // weapon that this booster is attached to
	weapon   *weapon // only for weapons
	charging bool    // shock: waiting for the discharge

	cell int
	dead bool
}

// Visible reports whether the item can be seen and taken.
func (p *Pickup) Visible() bool { return p.visible && !p.attached }

// Blinking reports whether the item is about to end.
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

// takeItems lets a tank take what it touches.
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

// wantedBy reports whether the tank takes the item without asking.
func (p *Pickup) wantedBy(b *Body) bool { return p.weapon == nil || b.tank.weapon == nil }

func (w *World) attach(p *Pickup, b *Body) {
	p.changedAt = w.time
	p.attached = true
	w.movePickup(p, b.Pos)
	if !p.defaultItem {
		w.emit(Event{Type: EventPickup, Kind: p.Kind, ID: p.ID, Ref: b.ID, Pos: p.Pos})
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

// disappear hides the item until it respawns.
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
	switch {
	case p.tank.dead:
		w.disappear(p)
	case !p.charging:
		if age > shockDelay+shockFade {
			w.disappear(p)
		}
	case age >= shockDelay:
		target := w.shockTarget(p, p.tank)
		if target == nil {
			w.disappear(p)
			return
		}
		p.charging = false
		w.emit(Event{Type: EventShock, ID: p.tank.ID, Ref: target.ID, Pos: p.Pos, Dir: target.Pos})
		w.damage(target, damage{amount: 1000, hit: target.Pos, by: p.tank.tank.player})
	}
}

// shockTarget returns the tank that a shock item would hit if owner had it.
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
