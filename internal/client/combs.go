package client

import (
	"math"
	"slices"

	"github.com/hajimehoshi/ebiten/v2"

	"tzod/internal/sim"
)

const (
	impactTime  = 0.237
	mostImpacts = 16
	impactDepth = 0.4
	waveSpeed   = 17.5
)

type impact struct {
	dir   sim.Vec2
	at    float64
	power float32
}

type comb struct {
	center  [3]float32
	flat    sim.Vec2
	corners [6]sim.Vec2
}

type dome struct {
	reach, size float32
	combs       []comb
}

func (d *dome) place(flat sim.Vec2) (sim.Vec2, bool) {
	const last = 0.97
	far := flat.Len()
	if far == 0 {
		return sim.Vec2{}, true
	}
	stretched := func(r float32) float32 {
		high := float32(math.Sqrt(float64(1 - r*r)))
		return r * d.reach / ((0.35 + 0.65*high) * d.size)
	}
	if far > stretched(last) {
		return flat.Mul(last * d.reach / far), false
	}
	lo, hi := float32(0), float32(last)
	for range 20 {
		if mid := (lo + hi) / 2; stretched(mid) < far {
			lo = mid
		} else {
			hi = mid
		}
	}
	return flat.Mul(lo * d.reach / far), true
}

func newDome(reach, size float32) *dome {
	const rings = 9
	d := &dome{reach: reach, size: size}
	for q := -rings; q <= rings; q++ {
		for r := -rings; r <= rings; r++ {
			middle := sim.Vec2{X: 1.5 * float32(q), Y: 1.7320508 * (float32(r) + float32(q)/2)}
			at, seen := d.place(middle)
			if !seen {
				continue
			}
			c := comb{flat: at, center: onDome(at.Mul(1 / reach))}
			for i := range c.corners {
				c.corners[i], _ = d.place(middle.Add(sim.Direction(float32(i) * math.Pi / 3)))
			}
			d.combs = append(d.combs, c)
		}
	}
	return d
}

func onDome(p sim.Vec2) [3]float32 {
	return [3]float32{p.X, p.Y, float32(math.Sqrt(float64(max(0, 1-p.Sqr()))))}
}

func apart(a, b [3]float32) float32 {
	return float32(math.Acos(float64(max(-1, min(1, a[0]*b[0]+a[1]*b[1]+a[2]*b[2])))))
}

func (h impact) point() [3]float32 {
	return onDome(h.dir.Mul(float32(math.Sqrt(1 - impactDepth*impactDepth))))
}

func (h impact) heat(far float32, now float64) float32 {
	age := float32(now - h.at)
	if age < 0 || age > impactTime {
		return 0
	}
	bell := func(x float32) float32 { return float32(math.Exp(-float64(x * x))) }
	fade := func(x float32) float32 { return float32(math.Exp(-float64(x))) }
	front := bell((far-waveSpeed*age)/0.34) * fade(far*0.4) * 1.25
	flash := bell(far/0.34) * fade(age*34) * 0.6
	ember := bell(far/0.75) * fade(age*11) * 0.4
	return h.power * (front + flash + ember) * min(1, (impactTime-age)*20)
}

func (v *tankView) strikeShield(s sim.BodyState, from sim.Vec2, damage float32, now float64) {
	v.impacts = slices.DeleteFunc(v.impacts, func(h impact) bool { return now-h.at > trailTime })
	if len(v.impacts) == mostImpacts {
		v.impacts = v.impacts[1:]
	}
	local := sim.Vec2{X: from.Dot(s.Dir), Y: s.Dir.Cross(from)}
	v.impacts = append(v.impacts, impact{local, now, min(1.2, 0.6+damage/90)})
}

func (c *canvas) drawImpacts(d *dome, impacts []impact, pos, dir sim.Vec2, now float64) {
	var vertices []ebiten.Vertex
	var indices []uint32
	k := float32(c.scale())
	put := func(p sim.Vec2, heat float32) {
		at := pos.Add(p.Rotate(dir)).Sub(c.origin).Mul(k)
		c.saw(stroke{at, dir, heat, 0, opaque})
		white := max(0, heat-0.6) * 1.1
		vertices = append(vertices, ebiten.Vertex{
			DstX: at.X, DstY: at.Y, SrcX: 1, SrcY: 1,
			ColorR: min(1, heat*0.25+white), ColorG: min(1, heat*0.6+white), ColorB: min(1, heat*1.15+white), ColorA: 0,
		})
	}
	points := make([][3]float32, 0, len(impacts))
	for _, h := range impacts {
		points = append(points, h.point())
	}
	total := func(at [3]float32) (heat float32) {
		for i, h := range impacts {
			heat += h.heat(apart(at, points[i]), now)
		}
		return min(1.1, heat)
	}
	const faintest = 0.03
	for _, x := range d.combs {
		heat := total(x.center)
		if heat < faintest {
			continue
		}
		first := uint32(len(vertices))
		push := x.flat.Mul(0.07 * heat)
		put(x.flat.Add(push), heat*0.42)
		for _, corner := range x.corners {
			put(x.flat.Add(push).Add(corner.Sub(x.flat).Mul(0.84+0.08*heat)), heat*0.98)
		}
		for i := range uint32(6) {
			indices = append(indices, first, first+1+i, first+1+(i+1)%6)
		}
	}
	const parts = 72
	first := uint32(len(vertices))
	for i := range parts {
		way := sim.Direction(float32(i) * 2 * math.Pi / parts)
		heat := total([3]float32{way.X, way.Y, 0})
		put(way.Mul(d.reach-2.2), 0)
		put(way.Mul(d.reach-0.5+heat), heat)
		put(way.Mul(d.reach+2.5+3*heat), 0)
		next := uint32((i + 1) % parts * 3)
		at := uint32(i * 3)
		for j := range uint32(2) {
			indices = append(indices, first+at+j, first+at+j+1, first+next+j, first+at+j+1, first+next+j, first+next+j+1)
		}
	}
	c.dst.DrawTriangles32(vertices, indices, whitePixel(), &ebiten.DrawTrianglesOptions{
		ColorScaleMode: ebiten.ColorScaleModePremultipliedAlpha, AntiAlias: true,
	})
}

func (g *game) drawShield(c *canvas, s sim.BodyState) {
	look, v := c.sprites.get("shield"), g.tanks[s.ID]
	ending := s.Flags&sim.FlagShieldEnding != 0
	blinked := ending && math.Mod(g.clock, 0.16) > 0.08
	if look.dome == nil {
		if !blinked {
			c.sprite("shield", g.frameOf("shield", animationRate), opaque, s.Pos, s.Dir)
		}
		return
	}
	var sparks []spark
	var impacts []impact
	if !blinked {
		all := sparksOf(s.ID, g.clock, ending)
		sparks = all[:]
	}
	if v != nil {
		impacts = v.impacts
	}
	c.drawCombs(look.dome, sparks, impacts, s.Pos, s.Dir, g.clock)
	if slices.ContainsFunc(impacts, func(h impact) bool { return g.clock-h.at < impactTime }) {
		c.drawImpacts(look.dome, impacts, s.Pos, s.Dir, g.clock)
	}
}

func (g *game) shieldHit(e sim.Event) {
	look, v, near := g.assets.sprites["shield"], g.tanks[e.ID], g.effects.near(e.Pos, attention)
	if look == nil || look.dome == nil || v == nil {
		if !near {
			return
		}
		side := e.Dir.Perp()
		for i := range 7 {
			for _, k := range [2]float32{-2, 2} {
				g.effects.add(particle{pos: e.Pos.Add(e.Dir.Mul(26)).Add(side.Mul(k * float32(i))), sprite: "particle_3", life: 0.1 + rnd(0.4), layer: layerAir})
			}
		}
		return
	}
	v.strikeShield(v.drawn, e.Dir, e.Value, g.clock)
	if !near {
		return
	}
	at := v.drawn.Pos.Add(e.Dir.Mul(look.dome.reach))
	for range 5 + int(min(9, e.Value/6)) {
		way := e.Dir.Rotate(sim.Direction(rnd(2.6) - 1.3))
		g.effects.add(particle{pos: at, vel: way.Mul(40 + rnd(110)), dir: way, sprite: "particle_3", size: 3 + rnd(3), life: 0.15 + rnd(0.3), slowing: true, layer: layerAir})
	}
	g.effects.lightOf(blueLight, at, 80, 0.4, 0.15)
}
