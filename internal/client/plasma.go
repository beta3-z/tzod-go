package client

import (
	"math"

	"tzod/internal/sim"
)

const (
	plasmaBody = iota
	plasmaUpper
	plasmaLower
	plasmaEmpty
	plasmaBall
	plasmaParts
)

const (
	plasmaReload = 0.3
	plasmaDelay  = 0.06
	prongsOpen   = 3.5
	prongsBack   = 1
)

var plasmaTone = tint{0.5, 1.5, 0.7, 0}

func plasmaCharge(age float64) float32 {
	k := float32(max(0, min(1, (age-plasmaDelay)/(plasmaReload-plasmaDelay))))
	return k * k * (3 - 2*k)
}

func (g *game) drawPlasma(c *canvas, s sim.BodyState, dir sim.Vec2, r recoil) bool {
	const name = "plasma_parts"
	v := g.tanks[s.ID]
	if v == nil || !g.has(name) {
		return false
	}
	age := math.Inf(1)
	if v.shotBy == sim.KindPlasma {
		age = g.clock - v.shotAt
	}
	open, charge := r.at(age, v.shotBoosted), plasmaCharge(age)
	pos := s.Pos.Sub(dir.Mul(r.jolt * open))
	out, back := dir.Perp().Mul(prongsOpen*open), pos.Sub(dir.Mul(prongsBack*open))
	draw := func(tone tint, shift sim.Vec2) {
		c.sprite(name, plasmaUpper, tone, back.Add(out).Add(shift), dir)
		c.sprite(name, plasmaLower, tone, back.Sub(out).Add(shift), dir)
		c.sprite(name, plasmaBody, tone, pos.Add(shift), dir)
	}
	draw(shadowTint, sim.Vec2{X: 2, Y: 2})
	draw(opaque, sim.Vec2{})
	if charge < 1 {
		c.sprite(name, plasmaEmpty, fade(1-charge), pos, dir)
	}
	k := charge * (0.8 + 0.2*float32(math.Sin(g.clock*7+float64(s.ID))))
	c.sprite(name, plasmaBall, tint{plasmaTone.r * k, plasmaTone.g * k, plasmaTone.b * k, 0}, pos, dir)
	return true
}
