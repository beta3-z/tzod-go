package client

import (
	"cmp"
	_ "embed"
	"image"
	"math"
	"slices"

	"github.com/hajimehoshi/ebiten/v2"

	"tzod/internal/sim"
)

const (
	waveStep   = 16
	deepFrame  = 4
	mostGlints = 8
)

var (
	waveLight = [3]float32{0.33, 0.52, 0.46}
	skyLight  = [3]float32{0.5, 0.74, 0.7}
	deepLight = [3]float32{0.11, 0.2, 0.19}
	foamLight = tint{0.24, 0.28, 0.25, 0}
)

//go:embed water.kage
var waterProgram []byte

type waves struct {
	light, foam *ebiten.Image
	top, slopes *ebiten.Image
	shader      *ebiten.Shader
	lamps       []shiner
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
	w.foam.Clear()
	g.waterCells(foam, "water_wet", area)
	g.paintWater(w, clock, detail)

	w.foam.Clear()
	g.waterCells(foam, "water_foam", area)
	w.cover(foam, surf, area, clock, 1, brighten)
}

func (g *game) paintWater(w *waves, clock float32, detail int) {
	if w.shader == nil {
		shader, err := ebiten.NewShader(waterProgram)
		if err != nil {
			panic(err)
		}
		w.shader = shader
	}
	size := w.light.Bounds().Size()
	w.top = resized(w.top, size)
	grid := g.pool.paintSlopes(w, size.Div(detail))
	w.lamps = slices.DeleteFunc(g.findLamps(w.lamps[:0]), func(l shiner) bool { return l.power <= 0 || l.radius <= 0 })
	slices.SortStableFunc(w.lamps, func(a, b shiner) int { return cmp.Compare(b.power*b.radius, a.power*a.radius) })
	w.lamps = w.lamps[:min(len(w.lamps), mostGlints)]
	var at, tone [mostGlints * 4]float32
	for i, l := range w.lamps {
		copy(at[i*4:], []float32{l.pos.X, l.pos.Y, l.radius * 1.5, l.power})
		copy(tone[i*4:], []float32{l.tone.r, l.tone.g, l.tone.b, 0})
	}
	wide, high := float32(size.X), float32(size.Y)
	corners := []ebiten.Vertex{{}, {DstX: wide, SrcX: wide}, {DstY: high, SrcY: high}, {DstX: wide, DstY: high, SrcX: wide, SrcY: high}}
	w.top.DrawTrianglesShader(corners, []uint16{0, 1, 2, 1, 2, 3}, w.shader, &ebiten.DrawTrianglesShaderOptions{
		Blend:  ebiten.BlendCopy,
		Images: [4]*ebiten.Image{w.light, w.slopes, w.foam},
		Uniforms: map[string]any{
			"Origin": []float32{w.origin.X, w.origin.Y}, "Grid": []float32{grid.X, grid.Y}, "Detail": float32(detail), "Time": clock,
			"Tone": waveLight[:], "Sky": skyLight[:], "Deep": deepLight[:], "Lamps": float32(len(w.lamps)), "LampAt": at[:], "LampTone": tone[:],
		},
	})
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
	c.dst.DrawImage(w.top, nil)
	op := &ebiten.DrawImageOptions{}
	op.ColorScale.Scale(foamLight.r, foamLight.g, foamLight.b, foamLight.a)
	c.dst.DrawImage(w.foam, op)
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
	const most = 40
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
	for _, side := range [2]float32{-15, 15} {
		for _, along := range [2]float32{-15, 15} {
			from := s.Pos.Add(s.Dir.Perp().Mul(side)).Add(s.Dir.Mul(along))
			if !g.inWater(from) {
				continue
			}
			wide, push := 3+3*weight, wakePower(weight)*min(1, moved/3)
			g.pool.lift(from.Add(heading.Mul(wide)), wide, push)
			g.pool.lift(from.Sub(heading.Mul(wide)), wide, -push)
		}
	}
}

func wakePower(weight float32) float32 { return 0.12 + 0.24*weight }
