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
	deepFrame  = 4
	mostGlints = 8
)

var (
	waveLight = [3]float32{0.33, 0.52, 0.46}
	skyLight  = [3]float32{0.5, 0.74, 0.7}
	deepLight = [3]float32{0.11, 0.2, 0.19}
	surfLight = [3]float32{0.24, 0.28, 0.25}
)

var (
	//go:embed water.kage
	waterProgram []byte
	//go:embed slopes.kage
	slopesProgram []byte
)

type waves struct {
	light, wet, surf, top, heights, slopes *ebiten.Image
	shader, sloping                        *ebiten.Shader
	vertices                               []ebiten.Vertex
	indices                                []uint32
	lamps                                  []shiner
	origin                                 sim.Vec2
	any                                    bool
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
	if !g.has("water_wet") || !g.has("water_foam") {
		return
	}
	area, any := g.seenWater(size, origin)
	if !any {
		return
	}
	w.any, w.origin = true, origin
	full := size.Mul(detail)
	w.light, w.wet, w.surf, w.top = resized(w.light, full), resized(w.wet, full), resized(w.surf, full), resized(w.top, full)

	clock := float32(math.Mod(g.clock, 6000))
	layer := func(img *ebiten.Image) *canvas {
		img.Clear()
		return &canvas{dst: img, sprites: g.assets.sprites, origin: origin, detail: detail}
	}
	g.effects.draw(layer(w.light), layerWater)
	g.waterCells(layer(w.wet), "water_wet", area)
	g.waterCells(layer(w.surf), "water_foam", area)
	g.paintWater(w, clock, detail)
}

func (g *game) paintWater(w *waves, clock float32, detail int) {
	if w.shader == nil {
		w.shader, w.sloping = mustShader(waterProgram), mustShader(slopesProgram)
	}
	size := w.light.Bounds().Size()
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
		Images: [4]*ebiten.Image{w.light, w.slopes, w.wet, w.surf},
		Uniforms: map[string]any{
			"Origin": []float32{w.origin.X, w.origin.Y}, "Grid": []float32{grid.X, grid.Y}, "Detail": float32(detail), "Time": clock,
			"Tone": waveLight[:], "Sky": skyLight[:], "Deep": deepLight[:], "Surf": surfLight[:], "Lamps": float32(len(w.lamps)), "LampAt": at[:], "LampTone": tone[:],
		},
	})
}

func mustShader(program []byte) *ebiten.Shader {
	shader, err := ebiten.NewShader(program)
	if err != nil {
		panic(err)
	}
	return shader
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
	w, s := &g.assets.waves, c.sprites.get(name)
	w.vertices, w.indices = w.vertices[:0], w.indices[:0]
	add := func(frame int, pos sim.Vec2) {
		from := s.frames[min(frame, len(s.frames)-1)].Bounds()
		at, k := pos.Sub(s.pivot).Sub(c.origin), float32(c.scale())
		first := uint32(len(w.vertices))
		for i := range 4 {
			right, down := i&1, i>>1
			w.vertices = append(w.vertices, ebiten.Vertex{
				DstX: (at.X + float32(right)*s.width) * k, DstY: (at.Y + float32(down)*s.height) * k,
				SrcX: float32(from.Min.X + right*from.Dx()), SrcY: float32(from.Min.Y + down*from.Dy()),
				ColorR: 1, ColorG: 1, ColorB: 1, ColorA: 1,
			})
		}
		w.indices = append(w.indices, first, first+1, first+2, first+1, first+2, first+3)
	}
	for y := area.Min.Y; y < area.Max.Y; y++ {
		for x := area.Min.X; x < area.Max.X; x++ {
			at, pos := [2]int{x, y}, sim.Vec2{X: float32(x*block + block/2), Y: float32(y*block + block/2)}
			if g.water[at] {
				add(deepFrame, pos)
			} else if g.inside(pos) {
				g.shore(at, func(frame int) { add(frame, pos) })
			}
		}
	}
	wide := float64(s.width) * c.scale() / float64(s.frames[0].Bounds().Dx())
	c.dst.DrawTriangles32(w.vertices, w.indices, s.sheet, &ebiten.DrawTrianglesOptions{Filter: filterFor(s, wide, false)})
}

func (c *canvas) drawWaves(w *waves) {
	if !w.any {
		return
	}
	c.dst.DrawImage(w.top, nil)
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
