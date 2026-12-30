package sim

import (
	"math"
	"slices"
)

type dynamics struct {
	lv Vec2
	av float32

	invMass    float32
	invInertia float32

	dryX, dryY, dryW          float32
	viscousX, viscousY, viscW float32

	percussion float32
	fragility  float32

	force    Vec2
	torque   float32
	impulse  Vec2
	momentum float32
}

type contact struct {
	a, b    *Body
	overlap overlap
	impulse float32
}

func (w *World) moveBody(b *Body, dt float32) {
	d := b.dyn

	dir := b.Dir.Rotate(Direction(d.av * dt)).Norm()
	w.moveTo(b, b.Pos.Add(d.lv.Mul(dt)))
	b.Dir = dir

	d.lv = d.lv.Add(d.force.Mul(dt).Add(d.impulse).Mul(d.invMass))
	d.av += (d.torque*dt + d.momentum) * d.invInertia
	d.force, d.torque, d.impulse, d.momentum = Vec2{}, 0, Vec2{}, 0

	side := dir.Perp()
	vx, vy := d.lv.Dot(dir), d.lv.Dot(side)
	n := d.lv.Norm()
	vx = friction(vx, d.dryX*dt*abs(n.Dot(dir))) * exp(-d.viscousX*dt)
	vy = friction(vy, d.dryY*dt*abs(n.Dot(side))) * exp(-d.viscousY*dt)
	d.lv = dir.Mul(vx).Add(side.Mul(vy))

	if d.viscW > 0 {
		e := exp(-d.viscW * dt)
		d.av = friction(d.av*e, d.dryW/d.viscW*(1-e))
	} else {
		d.av = friction(d.av, d.dryW*dt)
	}

	half := Vec2{b.halfLength, b.halfWidth}
	for _, cell := range w.cellsAround(b.Pos) {
		for _, other := range slices.Backward(w.cells[cell]) {
			if other == b {
				continue
			}
			if o, ok := other.intersectRect(half, b.Pos, b.Dir); ok {
				w.contacts = append(w.contacts, contact{a: b, b: other, overlap: o})
			}
		}
	}
}

func friction(v, amount float32) float32 {
	if v > 0 {
		return max(0, v-amount)
	}
	return min(0, v+amount)
}

func (w *World) resolveContacts() {
	const (
		iterations = 128
		elasticity = 0.65
		perDamage  = 60
		safeImpact = 3
	)
	const loudImpact = 0.3
	for i := range iterations {
		active := false
		for j := range w.contacts {
			c := &w.contacts[j]
			if c.a.dead || c.b.dead {
				continue
			}
			p := elasticity * c.a.separation(c.b, c.overlap.normal, c.overlap.point)
			if p < 0 {
				continue
			}
			active = true
			p = max(0.01*float32(i>>2), p)
			c.impulse += p

			if c.impulse/perDamage > safeImpact {
				w.impact(c, p/perDamage)
				if c.a.dead || c.b.dead {
					p *= 0.1
				}
			}

			push := c.overlap.normal.Mul(p + c.overlap.depth)
			c.a.push(c.overlap.point, push)
			c.b.push(c.overlap.point, push.Neg())
		}
		if !active {
			break
		}
	}
	for _, c := range w.contacts {
		if c.impulse > loudImpact*perDamage {
			w.emit(Event{Type: EventImpact, Pos: c.overlap.point, Value: c.impulse})
		}
	}
	clear(w.contacts)
	w.contacts = w.contacts[:0]
}

func (w *World) impact(c *contact, force float32) {
	a, b := c.a, c.b
	at, ownerA, ownerB := c.overlap.point, a.Player(), b.Player()
	if b.dyn != nil {
		w.damage(a, damage{force * b.dyn.percussion * a.dyn.fragility, at, ownerB})
		w.damage(b, damage{force * a.dyn.percussion * b.dyn.fragility, at, ownerA})
		return
	}
	w.damage(a, damage{force * a.dyn.fragility, at, ownerA})
	w.damage(b, damage{force * a.dyn.percussion, at, ownerA})
}

func (b *Body) separation(other *Body, n, at Vec2) float32 {
	d := b.dyn
	k1 := n.Cross(at.Sub(b.Pos))
	speed := d.av*k1 - n.Dot(d.lv)
	resist := k1*k1*d.invInertia + n.Sqr()*d.invMass
	if o := other.dyn; o != nil {
		k2 := at.Sub(other.Pos).Cross(n)
		speed += n.Dot(o.lv) + o.av*k2
		resist += k2*k2*o.invInertia + n.Sqr()*o.invMass
	}
	if resist == 0 {
		return -1
	}
	return 2 * speed / resist
}

func (b *Body) push(at, impulse Vec2) {
	if d := b.dyn; d != nil {
		d.lv = d.lv.Add(impulse.Mul(d.invMass))
		d.av += at.Sub(b.Pos).Cross(impulse) * d.invInertia
	}
}

func (d *dynamics) spinup() float32 {
	if d.viscW <= 0 {
		return d.av * abs(d.av) / d.dryW * 0.5
	}
	if d.dryW <= 0 {
		return d.av / d.viscW
	}
	rest := log(1+abs(d.av)*d.viscW/d.dryW) * d.dryW / d.viscW
	return float32(math.Copysign(float64((abs(d.av)-rest)/d.viscW), float64(d.av)))
}

func (b *Body) braking() Vec2 {
	d := b.dyn
	return b.Dir.Mul(d.brakingLength(d.lv.Dot(b.Dir)))
}

func (d *dynamics) brakingLength(v float32) float32 {
	if d.viscousX <= 0 {
		return v * abs(v) / d.dryX * 0.5
	}
	if d.dryX <= 0 {
		return v / d.viscousX
	}
	k := d.dryX / (d.viscousX * d.viscousX)
	return v/d.viscousX - sign(v)*k*(log(d.dryX+d.viscousX*abs(v))-log(d.dryX))
}

func (b *Body) applyImpulse(impulse, at Vec2) {
	if d := b.dyn; d != nil {
		d.impulse = d.impulse.Add(impulse)
		d.momentum += at.Sub(b.Pos).Cross(impulse)
	}
}
