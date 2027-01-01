package client

import (
	"math"

	"tzod/internal/sim"
)

const (
	boostRings = 3
	ringTime   = 2.6
	tankTop    = 0.45
)

func boosterTurn(clock float64) sim.Vec2 {
	const speed = 10
	return sim.Direction(float32(math.Mod(clock*speed, 2*math.Pi)))
}

func (g *game) drawBoost(c *canvas, s sim.BodyState, above bool) {
	if s.Flags&sim.FlagBooster != 0 {
		g.drawEnergy(c, s.Pos, g.clock, above)
	}
}

func (g *game) drawEnergy(c *canvas, pos sim.Vec2, clock float64, above bool) {
	if !g.has("booster_ring") {
		if above {
			c.sprite("booster", 0, opaque, pos, boosterTurn(clock))
		}
		return
	}
	ring := c.sprites.get("booster_ring")
	for i := range boostRings {
		part := float32(math.Mod(clock/ringTime+float64(i)/boostRings, 1))
		if (part >= tankTop) != above {
			continue
		}
		side := 84 - 62*part*(2-part)
		power := min(1, part*5) * min(1, (1-part)*3)
		c.sized(ring, 0, fade(power), pos, toRight, side, side)
	}
	if above {
		beat := 0.3 + 0.15*float32(math.Sin(clock*2*math.Pi/ringTime))
		c.sized(c.sprites.get("glow"), 0, tint{yellowLight.r * beat, yellowLight.g * beat * 0.75, 0, 0}, pos, toRight, 44, 44)
	}
}
