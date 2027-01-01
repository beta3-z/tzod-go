package client

import (
	"math"

	"github.com/hajimehoshi/ebiten/v2"

	"tzod/internal/sim"
)

const (
	groundDecals = 8
	wallStains   = 4
	motes        = 46
)

var decalLooks = [...]int{0, 0, 0, 0, 1, 1, 1, 3, 3, 2, 4, 5, 6, 7, 7}

var toRight = sim.Vec2{X: 1}

func scatter(a, b int) uint32 {
	h := uint32(a)*0x9e3779b1 ^ uint32(b)*0x85ebca77
	h = (h ^ h>>15) * 0x2c1b3c6d
	h = (h ^ h>>12) * 0x297a2d39
	return h ^ h>>15
}

func (g *game) has(sprite string) bool { return g.assets.sprites[sprite] != nil }

func (c *canvas) pattern(name string, area rect, shift sim.Vec2, scale float32, tone tint) {
	c.patternOn(ebiten.BlendSourceOver, name, area, shift, scale, tone)
}

func (c *canvas) patternOn(blend ebiten.Blend, name string, area rect, shift sim.Vec2, scale float32, tone tint) {
	s := c.sprites.get(name)
	size := c.size()
	x0, y0 := max(0, area.x-c.origin.X), max(0, area.y-c.origin.Y)
	x1, y1 := min(float32(size.X), area.x+area.w-c.origin.X), min(float32(size.Y), area.y+area.h-c.origin.Y)
	if x0 >= x1 || y0 >= y1 {
		return
	}
	pixels := s.frames[0].Bounds()
	kx, ky := float32(pixels.Dx())/(s.width*scale), float32(pixels.Dy())/(s.height*scale)
	wrap := func(x, limit float32) float32 {
		return float32(math.Mod(math.Mod(float64(x), float64(limit))+float64(limit), float64(limit)))
	}
	left := wrap((x0+c.origin.X-shift.X)*kx, float32(pixels.Dx())) + float32(pixels.Min.X)
	top := wrap((y0+c.origin.Y-shift.Y)*ky, float32(pixels.Dy())) + float32(pixels.Min.Y)
	corner := func(x, y float32) ebiten.Vertex {
		return ebiten.Vertex{
			DstX: x * float32(c.scale()), DstY: y * float32(c.scale()), SrcX: left + (x-x0)*kx, SrcY: top + (y-y0)*ky,
			ColorR: tone.r, ColorG: tone.g, ColorB: tone.b, ColorA: tone.a,
		}
	}
	c.dst.DrawTriangles(
		[]ebiten.Vertex{corner(x0, y0), corner(x1, y0), corner(x0, y1), corner(x1, y1)}, []uint16{0, 1, 2, 1, 2, 3}, s.frames[0],
		&ebiten.DrawTrianglesOptions{Blend: blend, Address: ebiten.AddressRepeat, Filter: ebiten.FilterLinear, ColorScaleMode: ebiten.ColorScaleModePremultipliedAlpha},
	)
}

func (g *game) drawDecal(c *canvas, at [2]int, pos sim.Vec2) {
	h := scatter(at[0], at[1])
	if h%100 >= 6 || len(g.grid[at]) > 0 || g.water[at] || !g.inside(pos) {
		return
	}
	frame := decalLooks[h>>8%uint32(len(decalLooks))]
	pos = pos.Add(sim.Vec2{X: float32(h>>12%17) - 8, Y: float32(h>>17%17) - 8})
	s := c.sprites.get("ground_decal")
	size := s.width * (0.7 + float32(h>>20%8)*0.07)
	c.sized(s, frame, opaque, pos, sim.Direction(float32(h>>22)), size, size)
}

func (g *game) drawWallShadow(c *canvas, at [2]int) {
	for _, id := range g.grid[at] {
		w := g.walls[id]
		if w.kind != sim.KindBrick && w.kind != sim.KindConcrete {
			continue
		}
		name := wallSprite(w.kind, w.corner)
		s := c.sprites.get(name)
		for step := float32(1); step <= 3; step++ {
			c.sized(s, g.wallFrame(w), tint{0, 0, 0, 0.16}, w.pos.Add(sim.Vec2{X: step * 3, Y: step * 3}), toRight, block, block)
		}
	}
}

func (c *canvas) shadow(s *sprite, pos, dir sim.Vec2) {
	c.sized(s, 0, tint{0, 0, 0, 0.3}, pos, dir, s.width*1.08, s.height*1.08)
	for step := float32(1); step <= 2; step++ {
		c.sized(s, 0, tint{0, 0, 0, 0.17}, pos.Add(sim.Vec2{X: step * 3, Y: step * 3}), dir, s.width, s.height)
	}
}

func (g *game) drawGlows(c *canvas) {
	for _, e := range g.effects.glows {
		k := e.age / e.life
		power := min(1, e.intensity) * (1 - k*k) * 0.5
		tone := e.tone
		if tone == (tint{}) {
			tone = blueLight
		}
		size := min(520, e.radius*1.5)
		at := e.pos
		if e.beam {
			at = e.pos.Add(e.to).Mul(0.5)
		}
		c.sized(c.sprites.get("glow"), 0, tint{tone.r * power, tone.g * power, tone.b * power, power}, at, toRight, size, size)
	}
}

func (g *game) drawMotes(c *canvas) {
	size := c.size()
	w, h := float64(size.X)+32, float64(size.Y)+32
	s := c.sprites.get("mote")
	wrap := func(x, limit float64) float32 { return float32(math.Mod(math.Mod(x, limit)+limit, limit)) - 16 }
	for i := range motes {
		seed := scatter(i, 77)
		depth := 1.05 + float64(i%5)*0.06
		sway := math.Sin(g.clock*0.7+float64(i)) * 9
		x := wrap(float64(seed%4096)+g.clock*(9+float64(i%7)*3)+sway-float64(c.origin.X)*depth, w)
		y := wrap(float64(seed>>12%4096)-g.clock*(5+float64(i%4)*3)-float64(c.origin.Y)*depth, h)
		power := float32(0.35 + 0.35*math.Sin(g.clock*1.3+float64(i)*2.1))
		side := 3 + float32(i%4)*1.2
		c.sized(s, 0, fade(power), c.origin.Add(sim.Vec2{X: x, Y: y}), toRight, side, side)
	}
}

func (g *game) drawAir(c *canvas) {
	size := c.size()
	w, h := float32(size.X), float32(size.Y)
	if g.has("cloud_shadow") {
		c.pattern("cloud_shadow", rect{c.origin.X, c.origin.Y, w, h}, sim.Vec2{X: 14, Y: 6}.Mul(float32(math.Mod(g.clock, 6000))), 5, opaque)
	}
	if g.has("mote") {
		g.drawMotes(c)
	}
	if g.has("vignette") {
		c.sized(c.sprites.get("vignette"), 0, opaque, c.origin.Add(sim.Vec2{X: w / 2, Y: h / 2}), toRight, w, h)
	}
}

func (g *game) fury(kind sim.Kind, pos sim.Vec2) {
	f, big := &g.effects, kind == sim.KindExplosionBig
	if big {
		g.burstWater(pos, 115, 200)
	} else {
		g.burstWater(pos, 60, 70)
	}
	soot, embers, ring, reach, decal := 5, 14, float32(150), float32(18), "ember_smallblast"
	if big {
		soot, embers, ring, reach, decal = 13, 46, 330, 40, "ember_bigblast"
	}
	if g.has(decal) {
		f.add(particle{pos: pos, dir: rndVec(1), sprite: decal, life: 5, fade: true, layer: layerGround})
	}
	if !f.near(pos, attention) {
		return
	}
	if g.has("shock_ring") {
		f.add(particle{pos: pos, sprite: "shock_ring", life: 0.34, size: 24, grow: ring, fade: true, layer: layerBlast})
	}
	if g.has("particle_soot") {
		for range soot {
			away := rndVec(rnd(reach))
			f.add(particle{
				pos: pos.Add(away), vel: away.Mul(0.9).Add(sim.Vec2{X: 12, Y: -22}), dir: rndVec(1), sprite: "particle_soot",
				life: 1 + rnd(1.7), size: 34 + rnd(24), grow: 34 + rnd(30), spin: rnd(1) - 0.5, layer: layerAir,
			})
		}
		for range embers {
			f.add(particle{
				pos: pos, vel: rndVec(50 + rnd(reach*7)), sprite: "particle_1", life: 0.5 + rnd(1), slowing: true, layer: layerAir,
			})
		}
	}
}

func (g *game) raiseDust(v *tankView, s sim.BodyState, moved float32) {
	const step = 11
	if !g.has("particle_dust") || !g.effects.near(s.Pos, attention) {
		return
	}
	for v.dust += min(moved, 40); v.dust > step; v.dust -= step {
		side := s.Dir.Perp().Mul(14)
		if rnd(2) < 1 {
			side = side.Mul(-1)
		}
		from := s.Pos.Sub(s.Dir.Mul(13)).Add(side)
		if g.inWater(from) {
			continue
		}
		g.effects.add(particle{
			pos: from.Add(rndVec(3)), vel: rndVec(9).Add(sim.Vec2{Y: -6}), dir: rndVec(1),
			sprite: "particle_dust", life: 0.5 + rnd(0.7), size: 14, grow: 18 + rnd(10), layer: layerGround,
		})
	}
}

func (g *game) burn(s sim.BodyState, hurt float32) {
	if !g.has("particle_soot") || hurt > 0.4 || rnd(1) > 0.35 {
		return
	}
	at := s.Pos.Sub(s.Dir.Mul(9)).Add(rndVec(rnd(9)))
	g.effects.add(particle{
		pos: at, vel: sim.Vec2{X: 10, Y: -30}.Add(rndVec(6)), dir: rndVec(1), sprite: "particle_soot", life: 0.8 + rnd(0.9),
		size: 14 + rnd(8), grow: 26 + rnd(14), spin: rnd(1) - 0.5, layer: layerAir,
	})
	if hurt < 0.25 {
		g.effects.add(particle{
			pos: at, vel: sim.Vec2{X: 4, Y: -26}, dir: rndVec(1), sprite: "projectile_fire", life: 0.2 + rnd(0.25),
			size: 9 + rnd(9), fade: true, layer: layerAir,
		})
		g.effects.light(at, 70+rnd(40), 0.5, 0.08)
	}
}

func (g *game) muzzleHaze(pos, dir sim.Vec2) {
	if !g.has("particle_dust") {
		return
	}
	for range 2 {
		g.effects.add(particle{
			pos: pos, vel: dir.Mul(40 + rnd(50)).Add(rndVec(10)), dir: rndVec(1), sprite: "particle_smoke", life: 0.3 + rnd(0.4),
			size: 12, grow: 18, slowing: true, layer: layerAir,
		})
	}
}
