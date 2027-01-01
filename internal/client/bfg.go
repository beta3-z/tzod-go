package client

import (
	"math"

	"tzod/internal/sim"
)

const (
	bfgRear = iota
	bfgFront
	bfgCollar
	bfgWindow
	bfgEmpty
	bfgParts
)

const (
	bfgPump   = 0.7
	bfgReload = 1.1
	bfgNose   = 16
	bfgShiver = 1.1
	bfgBall   = 0.75
	bfgPull   = 30

	clawTurn    = 0.25
	clawSpread  = 1.5
	clawBack    = 3
	clawRelease = 1.9
	clawSnap    = 0.05
	clawReturn  = 0.75
	clawShiver  = 0.14
	clawBeat    = 150
)

var clawHinge = sim.Vec2{X: -0.5, Y: 6.6}

var bfgTone = tint{0.1, 0.72, 0.25, 0}

type bfg struct {
	pumping bool
	age     float64
}

func (v *tankView) bfg(now float64) bfg {
	if v == nil || v.shotBy != sim.KindBFG {
		return bfg{age: math.Inf(1)}
	}
	return bfg{pumping: v.shots == 0 && !v.shotBoosted, age: now - v.shotAt}
}

func (b bfg) pumped() float32 {
	if !b.pumping || b.age < 0 || b.age > bfgPump+0.3 {
		return 0
	}
	return float32(min(1, b.age/bfgPump))
}

func (b bfg) glow(part int) float32 {
	if !b.pumping {
		k := float32(max(0, 1-b.age/0.8))
		return k * k
	}
	from := float32(part) * 0.22
	k := max(0, min(1, (b.pumped()-from)/0.34))
	return k * k * (3 - 2*k)
}

func (b bfg) empty() float32 {
	if b.pumping {
		return 0
	}
	return float32(max(0, 1-b.age/bfgReload))
}

func (b bfg) claws(boosted bool) (open, back float32) {
	if b.pumping {
		return b.pumped(), 0
	}
	if b.age < 0 || b.age >= clawReturn {
		return 0, 0
	}
	held := float32(1)
	if boosted {
		held = 0
	}
	if b.age < clawSnap {
		k := float32(b.age / clawSnap)
		return held + (clawRelease-held)*k, k
	}
	left := float32(1 - (b.age-clawSnap)/(clawReturn-clawSnap))
	k := left * left * (3 - 2*left)
	return clawRelease * k, k
}

func (b bfg) tremble() float32 {
	k := b.pumped()
	return clawShiver * k * k * k * k * float32(math.Sin(b.age*clawBeat))
}

func (c *canvas) claw(draw func(pos, dir sim.Vec2), pos, dir sim.Vec2, side, open, back float32) {
	turn := sim.Direction(side * clawTurn * open)
	hinge := sim.Vec2{X: clawHinge.X, Y: clawHinge.Y * side}
	shift := hinge.Sub(hinge.Rotate(turn)).Add(sim.Vec2{X: -clawBack * back, Y: side * clawSpread * open})
	draw(pos.Add(shift.Rotate(dir)), dir.Rotate(turn))
}

func (g *game) drawClaws(c *canvas, pos, dir sim.Vec2, tone tint, open, back float32) {
	for i, side := range [2]float32{-1, 1} {
		c.claw(func(pos, dir sim.Vec2) { c.sprite("bfg_parts", 1+i, tone, pos, dir) }, pos, dir, side, open, back)
	}
	c.sprite("bfg_parts", 0, tone, pos, dir)
}

func (g *game) drawClawGlow(c *canvas, part int, tone tint, pos, dir sim.Vec2, open, back float32) {
	s := c.sprites.get("bfg_glow")
	half := *s
	half.frames = s.frames[part : part+1]
	for i, side := range [2]float32{-1, 1} {
		p := half.part(sim.Vec2{Y: float32(i) * s.height / 2}, sim.Vec2{X: s.width, Y: float32(i+1) * s.height / 2})
		c.claw(func(pos, dir sim.Vec2) { c.sized(p, 0, tone, pos, dir, p.width, p.height) }, pos, dir, side, open, back)
	}
}

func (g *game) animateBFG(v *tankView, s sim.BodyState, dt float32) {
	pumped := v.bfg(g.clock).pumped()
	if pumped == 0 || pumped == 1 || !g.effects.near(s.Pos, attention) {
		v.pull = 0
		return
	}
	gun := s.Dir.Rotate(sim.Direction(s.Aim))
	nose := s.Pos.Add(gun.Mul(bfgNose))
	const apart = 0.012
	for v.pull += dt; v.pull > apart; v.pull -= apart {
		life := 0.16 + rnd(0.12)
		from := sim.Direction(rnd(2 * math.Pi)).Mul(bfgPull * (0.6 + rnd(0.5)))
		g.effects.add(particle{pos: nose.Add(from), vel: from.Mul(-1 / life), sprite: "particle_green", life: life, layer: layerAir})
	}
}

func (g *game) eachPumped(visit func(nose sim.Vec2, pumped float32)) {
	for s := range inOrder(g.bodies) {
		if s.Weapon != sim.KindBFG {
			continue
		}
		if pumped := g.tanks[s.ID].bfg(g.clock).pumped(); pumped > 0 {
			s = g.bodyNow(s)
			visit(s.Pos.Add(s.Dir.Rotate(sim.Direction(s.Aim)).Mul(bfgNose)), pumped)
		}
	}
}

func (g *game) drawBFG(c *canvas, s sim.BodyState, dir sim.Vec2, r recoil) bool {
	const name, glow = "weap_bfg", "bfg_glow"
	v := g.tanks[s.ID]
	if v == nil || !g.has(glow) {
		return false
	}
	now := v.bfg(g.clock)
	pumped, pos := now.pumped(), s.Pos
	if now.pumping {
		shiver := float64(bfgShiver * pumped * pumped)
		pos = pos.Add(sim.Vec2{X: float32(shiver * math.Sin(g.clock*97)), Y: float32(shiver * math.Cos(g.clock*121))})
	} else {
		pos = pos.Sub(dir.Mul(r.jolt * r.at(now.age, v.shotBoosted)))
	}
	alive := g.has("bfg_parts")
	open, back := now.claws(v.shotBoosted)
	open += now.tremble()
	if under := pos.Add(sim.Vec2{X: 2, Y: 2}); alive {
		g.drawClaws(c, under, dir, shadowTint, open, back)
		g.drawClaws(c, pos, dir, opaque, open, back)
	} else {
		c.sprite(name, 0, shadowTint, under, dir)
		c.sprite(name, 0, opaque, pos, dir)
	}
	if empty := now.empty(); empty > 0 {
		c.sprite(glow, bfgEmpty, fade(empty), pos, dir)
	}
	for part := bfgRear; part <= bfgWindow; part++ {
		if k := now.glow(part); k > 0 {
			tone := tint{bfgTone.r * k, bfgTone.g * k, bfgTone.b * k, 0}
			if onClaws := part == bfgFront || part == bfgCollar; alive && onClaws {
				g.drawClawGlow(c, part, tone, pos, dir, open, back)
			} else {
				c.sprite(glow, part, tone, pos, dir)
			}
		}
	}
	if pumped > 0 {
		ball := c.sprites.get("projectile_bfg")
		size := bfgBall * pumped * (1 + 0.08*float32(math.Sin(g.clock*40)))
		c.sized(ball, g.frameOf("projectile_bfg", 10), opaque, s.Pos.Add(dir.Mul(bfgNose)), dir, ball.width*size, ball.height*size)
	}
	return true
}
