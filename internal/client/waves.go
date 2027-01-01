package client

import (
	"image"
	"math"

	"github.com/hajimehoshi/ebiten/v2"

	"tzod/internal/sim"
)

const (
	waveStep  = 16
	deepFrame = 4

	frothLight = 1.6
)

var (
	waveLight = tint{0.46, 0.7, 0.62, 0}
	foamLight = tint{0.24, 0.28, 0.25, 0}
)

type waves struct {
	light, foam *ebiten.Image
	origin      sim.Vec2
	any         bool
	vertices    []ebiten.Vertex
	indices     []uint32
}

type waveLayer struct {
	frame       int
	turn, scale float32
	drift       sim.Vec2
	bend, pace  float32
}

var waveLayers = [3]waveLayer{
	{frame: 0, turn: 0.38, scale: 1, drift: sim.Vec2{X: 1.6, Y: 0.9}, bend: 5, pace: 0.32},
	{frame: 1, turn: 1.1, scale: 0.72, drift: sim.Vec2{X: -1, Y: 1.2}, bend: 7, pace: -0.24},
	{frame: 0, turn: 2.3, scale: 0.31, drift: sim.Vec2{X: 0.4, Y: -0.4}, bend: 9, pace: 0.16},
}

var lace = waveLayer{turn: 0.2, scale: 1, drift: sim.Vec2{X: 0.8, Y: 0.5}, bend: 3, pace: 0.5}

var surf = waveLayer{frame: 1, turn: 0.4, scale: 1.6, drift: sim.Vec2{X: 1.6, Y: -1.2}, bend: 6, pace: 0.3}

func (l waveLayer) source(p sim.Vec2, clock float32) sim.Vec2 {
	swing := func(x float32) float32 { return float32(math.Sin(float64(x))) }
	t := clock * l.pace
	bent := p.Add(sim.Vec2{
		X: l.bend * (swing(p.Y*0.031+t) + 0.6*swing(p.X*0.043-t*1.3+2)),
		Y: l.bend * (swing(p.X*0.027-t*0.9+1) + 0.6*swing(p.Y*0.047+t*1.2+4)),
	})
	return bent.Rotate(sim.Direction(l.turn)).Mul(l.scale).Add(l.drift.Mul(clock))
}

func (g *game) seenWater(size image.Point, origin sim.Vec2) (area image.Rectangle, any bool) {
	from, to := blockAt(origin), blockAt(origin.Add(sim.Vec2{X: float32(size.X), Y: float32(size.Y)}))
	for y := from[1] - 1; y <= to[1]+1; y++ {
		for x := from[0] - 1; x <= to[0]+1; x++ {
			if g.water[[2]int{x, y}] {
				area = area.Union(image.Rect(x-1, y-1, x+2, y+2))
			}
		}
	}
	return area, !area.Empty()
}

func (g *game) prepareWaves(size image.Point, origin sim.Vec2, detail int) {
	w := &g.assets.waves
	w.any = false
	if !g.has("water_light") || !g.has("water_wet") || !g.has("water_foam") {
		return
	}
	area, any := g.seenWater(size, origin)
	if !any {
		return
	}
	w.any, w.origin = true, origin
	w.light, w.foam = resized(w.light, size.Mul(detail)), resized(w.foam, size.Mul(detail))

	clock := float32(math.Mod(g.clock, 6000))
	light := &canvas{dst: w.light, sprites: g.assets.sprites, origin: origin, detail: detail}
	foam := &canvas{dst: w.foam, sprites: g.assets.sprites, origin: origin, detail: detail}
	brighten := ebiten.Blend{
		BlendFactorSourceRGB: ebiten.BlendFactorDestinationColor, BlendFactorSourceAlpha: ebiten.BlendFactorZero,
		BlendFactorDestinationRGB: ebiten.BlendFactorOne, BlendFactorDestinationAlpha: ebiten.BlendFactorOne,
		BlendOperationRGB: ebiten.BlendOperationAdd, BlendOperationAlpha: ebiten.BlendOperationAdd,
	}

	w.light.Clear()
	w.cover(light, waveLayers[0], area, clock, 0.32, ebiten.BlendSourceOver)
	for _, l := range waveLayers[1:] {
		w.cover(light, l, area, clock, 1, brighten)
	}
	g.effects.draw(light, layerWater)
	g.pool.draw(light)
	if g.has("foam_lace") && !g.pool.frothy.Empty() {
		w.foam.Clear()
		w.coverWith(foam, "foam_lace", lace, area, clock, 1, ebiten.BlendSourceOver)
		if g.pool.drawVeil(foam) {
			op := &ebiten.DrawImageOptions{Blend: ebiten.BlendLighter}
			op.ColorScale.Scale(frothLight, frothLight, frothLight, 0)
			w.light.DrawImage(w.foam, op)
		}
	}
	w.foam.Clear()
	g.waterCells(foam, "water_wet", area)
	w.light.DrawImage(w.foam, &ebiten.DrawImageOptions{Blend: ebiten.BlendDestinationIn})

	w.foam.Clear()
	g.waterCells(foam, "water_foam", area)
	w.cover(foam, surf, area, clock, 1, brighten)
}

func resized(img *ebiten.Image, size image.Point) *ebiten.Image {
	if img != nil && img.Bounds().Size() == size {
		return img
	}
	if img != nil {
		img.Deallocate()
	}
	return ebiten.NewImage(size.X, size.Y)
}

func (g *game) waterCells(c *canvas, name string, area image.Rectangle) {
	for y := area.Min.Y; y < area.Max.Y; y++ {
		for x := area.Min.X; x < area.Max.X; x++ {
			at, pos := [2]int{x, y}, sim.Vec2{X: float32(x*block + block/2), Y: float32(y*block + block/2)}
			if g.water[at] {
				c.sprite(name, deepFrame, opaque, pos, toRight)
			} else if g.inside(pos) {
				g.shore(c, name, at, pos)
			}
		}
	}
}

func (w *waves) cover(c *canvas, l waveLayer, area image.Rectangle, clock, power float32, blend ebiten.Blend) {
	w.coverWith(c, "water_light", l, area, clock, power, blend)
}

func (w *waves) coverWith(c *canvas, name string, l waveLayer, area image.Rectangle, clock, power float32, blend ebiten.Blend) {
	s := c.sprites.get(name)
	img := s.frames[min(l.frame, len(s.frames)-1)]
	bounds, k := img.Bounds(), float32(c.scale())
	dense := float32(bounds.Dx()) / s.width
	w.vertices, w.indices = w.vertices[:0], w.indices[:0]
	columns, rows := area.Dx()*block/waveStep, area.Dy()*block/waveStep
	for y := range rows + 1 {
		for x := range columns + 1 {
			p := sim.Vec2{X: float32(area.Min.X*block + x*waveStep), Y: float32(area.Min.Y*block + y*waveStep)}
			from, to := l.source(p, clock).Mul(dense), p.Sub(c.origin).Mul(k)
			w.vertices = append(w.vertices, ebiten.Vertex{
				DstX: to.X, DstY: to.Y, SrcX: float32(bounds.Min.X) + from.X, SrcY: float32(bounds.Min.Y) + from.Y,
				ColorR: power, ColorG: power, ColorB: power, ColorA: power,
			})
			if x < columns && y < rows {
				at := uint32(y*(columns+1) + x)
				below := at + uint32(columns+1)
				w.indices = append(w.indices, at, at+1, below, at+1, below, below+1)
			}
		}
	}
	c.dst.DrawTriangles32(w.vertices, w.indices, img, &ebiten.DrawTrianglesOptions{
		Address: ebiten.AddressRepeat, Filter: ebiten.FilterLinear, Blend: blend, ColorScaleMode: ebiten.ColorScaleModePremultipliedAlpha,
	})
}

func (c *canvas) drawWaves(w *waves) {
	if !w.any {
		return
	}
	for _, layer := range []struct {
		img  *ebiten.Image
		tone tint
	}{{w.light, waveLight}, {w.foam, foamLight}} {
		op := &ebiten.DrawImageOptions{}
		op.ColorScale.Scale(layer.tone.r, layer.tone.g, layer.tone.b, layer.tone.a)
		c.dst.DrawImage(layer.img, op)
	}
}

func (g *game) inWater(p sim.Vec2) bool {
	const shoreReach = 7
	at := blockAt(p)
	for y := at[1] - 1; y <= at[1]+1; y++ {
		for x := at[0] - 1; x <= at[0]+1; x++ {
			if !g.water[[2]int{x, y}] {
				continue
			}
			near := sim.Vec2{X: fit(p.X, 0, float32(x*block), float32((x+1)*block)), Y: fit(p.Y, 0, float32(y*block), float32((y+1)*block))}
			if near.Sub(p).Len() < shoreReach {
				return true
			}
		}
	}
	return false
}

func (g *game) stirWater(v *tankView, s sim.BodyState, was sim.Vec2) {
	const most, foamStep = 40, 9
	if !g.has("water_wet") || len(g.water) == 0 || v.lastDir == (sim.Vec2{}) {
		return
	}
	weight := trackDepth(sim.GroundLoad(g.players[s.PlayerID].Class, s.Weapon))
	moved := min(most, s.Pos.Sub(was).Len()+s.Dir.Sub(v.lastDir).Len()*15)
	if moved < 0.05 || !g.ready() {
		return
	}
	heading := s.Pos.Sub(was)
	if heading.Len() < 0.05 {
		heading = s.Dir
	}
	heading = heading.Norm()
	v.wake += moved
	for _, side := range [2]float32{-15, 15} {
		for _, along := range [2]float32{-15, 15} {
			from := s.Pos.Add(s.Dir.Perp().Mul(side)).Add(s.Dir.Mul(along))
			if !g.inWater(from) {
				continue
			}
			wide, push := 3+3*weight, wakePower(weight)*min(1, moved/3)
			g.pool.lift(from.Add(heading.Mul(wide)), wide, push)
			g.pool.lift(from.Sub(heading.Mul(wide)), wide, -push)
			if v.wake > foamStep {
				g.pool.whip(from, 0, 2+4*weight, 0.45+0.5*weight)
			}
		}
	}
	if v.wake > foamStep {
		v.wake = 0
	}
}

func wakePower(weight float32) float32 { return 0.12 + 0.24*weight }
