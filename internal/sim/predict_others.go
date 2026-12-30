package sim

import "slices"

func (p *Predictor) place(b *Body, s BodyState) {
	p.w.moveTo(b, s.Pos)
	b.Dir = s.Dir
	d := b.dyn
	if d == nil {
		return
	}
	d.lv, d.av = s.Velocity, s.Rotation
	d.force, d.torque = Vec2{}, 0
	d.impulse, d.momentum = Vec2{}, 0
	if b.tank != nil {
		b.tank.control.Gas = b.gasToKeepSpeed()
	}
}

func (b *Body) gasToKeepSpeed() float32 {
	d := b.dyn
	speed := d.lv.Dot(b.Dir)
	drag := (abs(speed)*d.viscousX + d.dryX) / d.invMass
	return min(1, max(-1, speed*drag/b.tank.enginePower))
}

func (p *Predictor) restoreOthers() {
	for _, b := range p.w.movable {
		if b != p.own {
			p.place(b, p.sent[b.ID])
			b.Health = p.sent[b.ID].Health
		}
	}
}

func (p *Predictor) moveOthers(than uint32, newer bool) {
	for _, b := range slices.Backward(p.w.movable) {
		if b == p.own || (b.ID > than) != newer || p.restsFarAway(b) {
			continue
		}
		if b.tank != nil {
			b.drive()
		}
		if b.Kind == KindCrate && b.dyn.struck() {
			p.pushed[b.ID] = p.w.tick
		}
		p.w.moveBody(b, Step)
	}
}

func (p *Predictor) restsFarAway(b *Body) bool {
	const near = 4 * BlockSize
	if b.dyn.moves() || b.dyn.struck() {
		return false
	}
	return p.own == nil || b.Pos.Sub(p.own.Pos).Sqr() > near*near
}

func (p *Predictor) Pushed() map[uint32]uint64 { return p.pushed }

func (d *dynamics) moves() bool { return d.lv != Vec2{} || d.av != 0 }

func (d *dynamics) struck() bool { return d.impulse != Vec2{} || d.momentum != 0 }

func (p *Predictor) keepMovingPushed() {
	others := map[*Body]bool{}
	for _, c := range p.w.contacts {
		others[c.a] = others[c.a] || c.b.tank != nil && c.b != p.own
		others[c.b] = others[c.b] || c.a.tank != nil && c.a != p.own
	}
	for id := range p.pushed {
		if b := p.w.bodies[id]; b != nil && b.dyn.moves() && !others[b] {
			p.pushed[id] = p.w.tick
		}
	}
}

func (p *Predictor) notePushed() {
	p.keepMovingPushed()
	noted := func(b *Body) bool { return b.Kind == KindCrate && p.pushed[b.ID] == p.w.tick }
	pushes := func(b *Body) bool { return (b == p.own || noted(b)) && b.dyn.moves() }
	for more := true; more; {
		more = false
		for _, c := range p.w.contacts {
			for _, pair := range [2][2]*Body{{c.a, c.b}, {c.b, c.a}} {
				if by, crate := pair[0], pair[1]; crate.Kind == KindCrate && pushes(by) && !noted(crate) {
					p.pushed[crate.ID] = p.w.tick
					more = true
				}
			}
		}
	}
}
