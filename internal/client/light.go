package client

import (
	"cmp"
	"image"
	"math"
	"slices"

	"github.com/hajimehoshi/ebiten/v2"

	"tzod/internal/protocol"
	"tzod/internal/sim"
)

const (
	plainLight = iota
	shadowLight
	softLight
	lightLevels
)

const (
	lightScale    = 4
	softLamps     = 12
	mostLamps     = 48
	lampSize      = 7
	fewestRays    = 24
	lightOnThings = 1.8
	lightInAir    = 0.2
)

type shiner struct {
	pos    sim.Vec2
	radius float32
	tone   tint
	power  float32
}

func (l shiner) reaches(far float32, size image.Point, origin sim.Vec2) bool {
	p := l.pos.Sub(origin)
	return p.X >= -far && p.Y >= -far && p.X <= float32(size.X)+far && p.Y <= float32(size.Y)+far
}

type edge struct{ a, b, out sim.Vec2 }

type casting struct {
	a, b     sim.Vec2
	from, to float32
}

type lightMap struct {
	img      *ebiten.Image
	origin   sim.Vec2
	lit      bool
	lamps    []shiner
	edges    []edge
	casting  []casting
	rays     []ray
	vertices []ebiten.Vertex
	indices  []uint32
}

type ray struct {
	dir          sim.Vec2
	angle, reach float32
}

const (
	sideLeft = 1 << iota
	sideTop
	sideRight
	sideBottom
)

var cornerSides = [5]uint8{
	sideLeft | sideTop | sideRight | sideBottom, sideLeft | sideTop, sideRight | sideTop, sideRight | sideBottom, sideLeft | sideBottom,
}

func (g *game) opaqueWall(at [2]int) (corner int, ok bool) {
	for _, id := range g.grid[at] {
		if w := g.walls[id]; w.kind == sim.KindBrick || w.kind == sim.KindConcrete {
			return w.corner, true
		}
	}
	return 0, false
}

func (g *game) sidesOf(at [2]int) uint8 {
	if corner, ok := g.opaqueWall(at); ok {
		return cornerSides[corner]
	}
	return 0
}

func diagonalOf(corner int, x, y float32) edge {
	const k = math.Sqrt2 / 2
	lt, rt := sim.Vec2{X: x, Y: y}, sim.Vec2{X: x + block, Y: y}
	lb, rb := sim.Vec2{X: x, Y: y + block}, sim.Vec2{X: x + block, Y: y + block}
	switch corner {
	case 1:
		return edge{rt, lb, sim.Vec2{X: k, Y: k}}
	case 2:
		return edge{lt, rb, sim.Vec2{X: -k, Y: k}}
	case 3:
		return edge{rt, lb, sim.Vec2{X: -k, Y: -k}}
	}
	return edge{lt, rb, sim.Vec2{X: k, Y: -k}}
}

func (g *game) wallEdges(list []edge, from, to [2]int) []edge {
	type run struct {
		side, facing uint8
		dx, dy       int
		out          sim.Vec2
	}
	along := func(r run, x, y int, open *int) {
		at := [2]int{x, y}
		if g.sidesOf(at)&r.side == 0 || g.sidesOf([2]int{x + r.dx, y + r.dy})&r.facing != 0 {
			*open = -1
			return
		}
		a := sim.Vec2{X: float32((x + max(0, r.dx)) * block), Y: float32((y + max(0, r.dy)) * block)}
		b := a.Add(sim.Vec2{X: float32(r.dy * r.dy * block), Y: float32(r.dx * r.dx * block)})
		if *open >= 0 {
			list[*open].b = b
			return
		}
		*open = len(list)
		list = append(list, edge{a, b, r.out})
	}
	rows := [2]run{{sideTop, sideBottom, 0, -1, sim.Vec2{Y: -1}}, {sideBottom, sideTop, 0, 1, sim.Vec2{Y: 1}}}
	columns := [2]run{{sideLeft, sideRight, -1, 0, sim.Vec2{X: -1}}, {sideRight, sideLeft, 1, 0, sim.Vec2{X: 1}}}
	for y := from[1]; y <= to[1]; y++ {
		open := [2]int{-1, -1}
		for x := from[0]; x <= to[0]; x++ {
			for i, r := range rows {
				along(r, x, y, &open[i])
			}
			if corner, ok := g.opaqueWall([2]int{x, y}); ok && corner > 0 {
				list = append(list, diagonalOf(corner, float32(x*block), float32(y*block)))
			}
		}
	}
	for x := from[0]; x <= to[0]; x++ {
		open := [2]int{-1, -1}
		for y := from[1]; y <= to[1]; y++ {
			for i, r := range columns {
				along(r, x, y, &open[i])
			}
		}
	}
	return list
}

func (g *game) insideWall(p sim.Vec2) bool {
	at := blockAt(p)
	corner, ok := g.opaqueWall(at)
	if !ok || corner == 0 {
		return ok
	}
	d := diagonalOf(corner, float32(at[0]*block), float32(at[1]*block))
	return p.Sub(d.a).Dot(d.out) < 0
}

func (g *game) outOfWall(p sim.Vec2, edges []edge) (sim.Vec2, bool) {
	if !g.insideWall(p) {
		return p, true
	}
	const above = 1
	best, near := p, float32(block)
	for _, e := range edges {
		depth := -p.Sub(e.a).Dot(e.out)
		way := e.b.Sub(e.a)
		if t := p.Sub(e.a).Dot(way); depth < 0 || depth >= near || t < 0 || t > way.Sqr() {
			continue
		}
		if out := p.Add(e.out.Mul(depth + above)); !g.insideWall(out) {
			best, near = out, depth
		}
	}
	return best, near < block
}

func (m *lightMap) look(l shiner, reach float32) {
	const aside = 0.0007
	m.casting, m.rays = m.casting[:0], m.rays[:0]
	for i := range fewestRays {
		m.rays = append(m.rays, ray{angle: (float32(i)+0.5)*2*math.Pi/fewestRays - math.Pi, reach: reach})
	}
	for _, e := range m.edges {
		if far := l.pos.Sub(e.a).Dot(e.out); far >= 0 || far < -reach {
			continue
		}
		a, b := e.a.Sub(l.pos), e.b.Sub(l.pos)
		way := b.Sub(a)
		if a.Add(way.Mul(min(1, max(0, -a.Dot(way)/way.Sqr())))).Sqr() > reach*reach {
			continue
		}
		if a.Cross(b) < 0 {
			a, b = b, a
		}
		c := casting{a: a, b: b, from: angleOf(a), to: angleOf(b)}
		m.casting = append(m.casting, c)
		for _, angle := range [4]float32{c.from - aside, c.from + aside, c.to - aside, c.to + aside} {
			m.rays = append(m.rays, ray{angle: angle, reach: reach})
		}
	}
	slices.SortFunc(m.rays, func(a, b ray) int { return cmp.Compare(a.angle, b.angle) })
	for i := range m.rays {
		m.rays[i].dir = sim.Direction(m.rays[i].angle)
	}
	for _, c := range m.casting {
		if c.from <= c.to {
			m.stop(c, c.from, c.to)
		} else {
			m.stop(c, c.from, 4)
			m.stop(c, -4, c.to)
		}
	}
}

func angleOf(p sim.Vec2) float32 { return float32(math.Atan2(float64(p.Y), float64(p.X))) }

func (m *lightMap) stop(c casting, from, to float32) {
	first, _ := slices.BinarySearchFunc(m.rays, from, func(r ray, angle float32) int { return cmp.Compare(r.angle, angle) })
	way := c.b.Sub(c.a)
	for i := first; i < len(m.rays) && m.rays[i].angle <= to; i++ {
		r := &m.rays[i]
		if across := r.dir.Cross(way); across != 0 {
			if far := c.a.Cross(way) / across; far > 0 {
				r.reach = min(r.reach, far)
			}
		}
	}
}

func (m *lightMap) shine(l shiner, glow *ebiten.Image, power float32) {
	reach := l.radius * 1.02
	m.look(l, reach)
	first := uint32(len(m.vertices))
	bounds := glow.Bounds()
	middle := sim.Vec2{X: float32(bounds.Min.X+bounds.Max.X) / 2, Y: float32(bounds.Min.Y+bounds.Max.Y) / 2}
	texels := float32(bounds.Dx()) / 2 / l.radius
	put := func(p sim.Vec2) {
		at := l.pos.Add(p).Sub(m.origin).Mul(1. / lightScale)
		m.vertices = append(m.vertices, ebiten.Vertex{
			DstX: at.X, DstY: at.Y, SrcX: middle.X + p.X*texels, SrcY: middle.Y + p.Y*texels,
			ColorR: l.tone.r * power, ColorG: l.tone.g * power, ColorB: l.tone.b * power, ColorA: power,
		})
	}
	put(sim.Vec2{})
	for _, r := range m.rays {
		put(r.dir.Mul(r.reach))
	}
	n := uint32(len(m.rays))
	for i := range n {
		m.indices = append(m.indices, first, first+1+i, first+1+(i+1)%n)
	}
}

func (g *game) findLamps(list []shiner) []shiner {
	add := func(pos sim.Vec2, radius float32, tone tint, power float32) {
		list = append(list, shiner{pos, radius, tone, power})
	}
	for _, e := range g.effects.glows {
		k := e.age / e.life
		power := min(1, e.intensity) * (1 - k*k)
		tone := e.tone
		if tone == (tint{}) {
			tone = blueLight
		}
		radius := min(360, e.radius*1.3)
		if !e.beam {
			add(e.pos, radius, tone, power)
			continue
		}
		for _, at := range [3]float32{0.1, 0.5, 0.9} {
			add(e.pos.Add(e.to.Sub(e.pos).Mul(at)), radius, tone, power*0.6)
		}
	}
	for s := range inOrder(g.bodies) {
		if s.Kind == sim.KindTank && s.Flags&sim.FlagBooster != 0 {
			add(g.bodyNow(s).Pos, 100, yellowLight, 0.35)
		}
	}
	for i := range inOrder(g.items) {
		if i.Visible && i.Boosted {
			add(i.Pos, 90, yellowLight, 0.3)
		}
	}
	g.eachProjectile(func(p protocol.Projectile) {
		switch p.Kind {
		case sim.KindRocket:
			add(p.Pos, 110, warmLight, 0.6)
		case sim.KindPlasmaClod:
			add(p.Pos, 120, greenLight, 0.6)
		case sim.KindBFGCore:
			add(p.Pos, 260, greenLight, 0.9)
		}
	})
	g.eachPumped(func(nose sim.Vec2, pumped float32) { add(nose, 80+180*pumped, greenLight, 0.9*pumped) })
	return list
}

func (g *game) prepareLight(width, height int, origin sim.Vec2) {
	m := &g.assets.lightMap
	m.lit = false
	if g.assets.light == plainLight || !g.has("glow") {
		return
	}
	m.lamps = slices.DeleteFunc(g.findLamps(m.lamps[:0]), func(l shiner) bool {
		return !l.reaches(l.radius, image.Pt(width, height), origin)
	})
	if len(m.lamps) == 0 {
		return
	}
	slices.SortStableFunc(m.lamps, func(a, b shiner) int { return cmp.Compare(b.power*b.radius, a.power*a.radius) })
	m.lamps = m.lamps[:min(len(m.lamps), mostLamps)]
	w, h := width/lightScale+2, height/lightScale+2
	if m.img == nil || m.img.Bounds().Dx() != w || m.img.Bounds().Dy() != h {
		if m.img != nil {
			m.img.Deallocate()
		}
		m.img = ebiten.NewImage(w, h)
	}
	step := func(x float32) float32 { return float32(math.Floor(float64(x/lightScale))) * lightScale }
	m.origin = sim.Vec2{X: step(origin.X), Y: step(origin.Y)}
	glow := g.assets.sprites.get("glow").frames[0]
	m.vertices, m.indices = m.vertices[:0], m.indices[:0]
	for i, l := range m.lamps {
		reach := sim.Vec2{X: l.radius, Y: l.radius}
		m.edges = g.wallEdges(m.edges[:0], blockAt(l.pos.Sub(reach)), blockAt(l.pos.Add(reach)))
		pos, ok := g.outOfWall(l.pos, m.edges)
		if !ok {
			continue
		}
		l.pos = pos
		if g.assets.light < softLight || i >= softLamps {
			m.shine(l, glow, l.power)
			continue
		}
		const samples = 4
		for n := range samples {
			part := l
			part.pos = pos.Add(sim.Direction(0.5 + float32(n)*2*math.Pi/samples).Mul(lampSize))
			if g.insideWall(part.pos) {
				part.pos = pos
			}
			m.shine(part, glow, l.power/samples)
		}
	}
	m.img.Clear()
	m.img.DrawTriangles32(m.vertices, m.indices, glow, &ebiten.DrawTrianglesOptions{
		Blend: ebiten.BlendLighter, Filter: ebiten.FilterLinear, Address: ebiten.AddressClampToZero,
		ColorScaleMode: ebiten.ColorScaleModePremultipliedAlpha,
	})
	m.lit = true
}

var brighten = ebiten.Blend{
	BlendFactorSourceRGB: ebiten.BlendFactorDestinationColor, BlendFactorSourceAlpha: ebiten.BlendFactorZero,
	BlendFactorDestinationRGB: ebiten.BlendFactorOne, BlendFactorDestinationAlpha: ebiten.BlendFactorOne,
	BlendOperationRGB: ebiten.BlendOperationAdd, BlendOperationAlpha: ebiten.BlendOperationAdd,
}

func (c *canvas) shineOn(m *lightMap, r *relief) {
	if !m.lit {
		return
	}
	draw := func(power float32, blend ebiten.Blend) {
		op := &ebiten.DrawImageOptions{Filter: ebiten.FilterLinear, Blend: blend}
		op.GeoM.Scale(lightScale, lightScale)
		op.GeoM.Translate(float64(m.origin.X-c.origin.X), float64(m.origin.Y-c.origin.Y))
		op.GeoM.Scale(c.scale(), c.scale())
		op.ColorScale.Scale(power, power, power, 0)
		c.dst.DrawImage(m.img, op)
	}
	if r.any {
		c.shineOnRelief(m, r)
		return
	}
	draw(lightOnThings, brighten)
	draw(lightInAir, ebiten.BlendLighter)
}
