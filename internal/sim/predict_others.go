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
		p.w.moveBody(b, Step)
	}
}

func (p *Predictor) restsFarAway(b *Body) bool {
	const near = 4 * BlockSize
	if b.dyn.lv != (Vec2{}) || b.dyn.av != 0 {
		return false
	}
	return p.own == nil || b.Pos.Sub(p.own.Pos).Sqr() > near*near
}
