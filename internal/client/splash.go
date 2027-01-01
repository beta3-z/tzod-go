package client

import (
	"math"
	"slices"

	"tzod/internal/sim"
)

const (
	dropWeight = 340
	mostDrops  = 500
)

type drop struct {
	pos, vel     sim.Vec2
	height, rise float32
	size, wait   float32
}

func awayFrom(center, p sim.Vec2) sim.Vec2 {
	if way := p.Sub(center); way.Len() > 1 {
		return way.Norm()
	}
	return rndVec(1)
}

func (g *game) burstWater(pos sim.Vec2, reach float32, drops int) {
	if !g.has("water_drop") || !g.effects.near(pos, attention) || !g.ready() {
		return
	}
	g.pool.blasts = append(g.pool.blasts, blast{at: pos, reach: 1.7 * reach})
	const spread = blastPace * sim.TickRate
	for range drops {
		far := float32(math.Sqrt(float64(rnd(1))))
		p := pos.Add(rndVec(reach * far))
		if !g.inWater(p) || len(g.drops) >= mostDrops {
			continue
		}
		near := 1 - 0.55*far
		way := awayFrom(pos, p).Rotate(sim.Direction((rnd(1) - rnd(1)) * 0.5))
		g.drops = append(g.drops, drop{
			pos: p, vel: way.Mul((30 + rnd(150)) * near), rise: (60 + rnd(160)) * near,
			size: 0.22 + 0.7*rnd(1)*rnd(1), wait: max(0, reach*far-blastStart)/spread + rnd(0.03),
		})
	}
}

func (g *game) stepDrops(dt float32) {
	for i := range g.drops {
		d := &g.drops[i]
		if d.wait -= dt; d.wait > 0 {
			continue
		}
		d.rise -= dropWeight * dt
		d.height += d.rise * dt
		d.pos = d.pos.Add(d.vel.Mul(dt))
		if d.height <= 0 && d.rise < 0 {
			g.dropLands(*d)
		}
	}
	g.drops = slices.DeleteFunc(g.drops, drop.landed)
}

func (d drop) nearness() float32 { return 1 + max(0, d.height)/45 }

func (d drop) landed() bool { return d.wait <= 0 && d.height <= 0 && d.rise < 0 }

func (g *game) dropLands(d drop) {
	if !g.inWater(d.pos) {
		g.effects.add(particle{
			pos: d.pos, dir: rndVec(1), sprite: "wet_spot", life: 2.5 + rnd(3), size: 3 + 5*d.size, fade: true, layer: layerGround,
		})
		return
	}
	if g.ready() {
		g.pool.lift(d.pos, 2.2+d.size, 0.14+0.2*d.size)
	}
	g.effects.add(particle{pos: d.pos, sprite: "glow", life: 0.2, size: 3, grow: 5 * d.size, fade: true, layer: layerWater})
}

func (g *game) drawDrops(c *canvas) {
	if len(g.drops) == 0 {
		return
	}
	s, shade := c.sprites.get("water_drop"), c.sprites.get("wet_spot")
	for _, d := range g.drops {
		if d.wait > 0 {
			continue
		}
		side, aside := s.width*d.size*d.nearness(), d.height*0.22
		c.sized(shade, 0, fade(0.6), d.pos.Add(sim.Vec2{X: aside, Y: aside}), toRight, side, side)
		c.sized(s, 0, fade(0.9), d.pos, toRight, side, side)
	}
}
