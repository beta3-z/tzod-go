package client

import (
	"encoding/binary"
	"image"
	"math"
	"slices"

	"github.com/hajimehoshi/ebiten/v2"

	"tzod/internal/sim"
)

const (
	poolCell      = 2
	rippleStretch = 0.4
	rippleDamp    = 0.976
	rippleEnd     = 0.006
	cellsInBlock  = block / poolCell
	poolMargin    = 8
	poolSpare     = 4
	blastPace     = 9.6
	blastPower    = 0.34
	blastStart    = 26
	blastWave     = 30
)

type pool struct {
	blocks        int
	lake, window  image.Rectangle
	left, top     int
	width, height int
	wet           []bool
	level, speed  []float32
	blasts        []blast
	awake         image.Rectangle
	pixels        []byte
}

type blast struct {
	at           sim.Vec2
	reach, front float32
}

func (g *game) fillPool() {
	p := &g.pool
	if p.blocks != len(g.water) {
		p.lake = image.Rectangle{}
		for at := range g.water {
			p.lake = p.lake.Union(image.Rect(at[0]-1, at[1]-1, at[0]+2, at[1]+2))
		}
	} else if g.blocksAround(poolSpare).Intersect(p.lake).In(p.window) {
		return
	}
	old := *p
	p.blocks, p.window = len(g.water), g.blocksAround(poolMargin).Intersect(p.lake)
	p.left, p.top = p.window.Min.X*cellsInBlock, p.window.Min.Y*cellsInBlock
	p.width, p.height = p.window.Dx()*cellsInBlock, p.window.Dy()*cellsInBlock
	p.wet = make([]bool, p.width*p.height)
	p.level, p.speed = make([]float32, len(p.wet)), make([]float32, len(p.wet))
	p.awake = image.Rectangle{}
	if p.window.Empty() {
		p.blasts = nil
		return
	}
	g.flood()
	p.keepWaves(&old)
}

func (g *game) blocksAround(margin int) image.Rectangle {
	sight := g.effects.sight
	if sight.Empty() {
		corner := image.Pt(int(g.camera.X)-viewHeight, int(g.camera.Y)-viewHeight/2)
		sight = image.Rectangle{Min: corner, Max: corner.Add(image.Pt(2*viewHeight, viewHeight))}
	}
	from := blockAt(sim.Vec2{X: float32(sight.Min.X), Y: float32(sight.Min.Y)})
	to := blockAt(sim.Vec2{X: float32(sight.Max.X), Y: float32(sight.Max.Y)})
	return image.Rect(from[0], from[1], to[0]+1, to[1]+1).Inset(-margin)
}

func (g *game) flood() {
	const beach = (shoreReach + poolCell) / poolCell
	p := &g.pool
	inner := image.Rect(1, 1, p.width-1, p.height-1)
	var stamp []image.Point
	for y := -beach; y < cellsInBlock+beach; y++ {
		for x := -beach; x < cellsInBlock+beach; x++ {
			if shoreDistance([2]int{}, sim.Vec2{X: (float32(x) + 0.5) * poolCell, Y: (float32(y) + 0.5) * poolCell}) < shoreReach {
				stamp = append(stamp, image.Pt(x, y))
			}
		}
	}
	around := p.window.Inset(-1)
	for y := around.Min.Y; y < around.Max.Y; y++ {
		for x := around.Min.X; x < around.Max.X; x++ {
			if !g.water[[2]int{x, y}] {
				continue
			}
			corner := image.Pt(x*cellsInBlock-p.left, y*cellsInBlock-p.top)
			for _, cell := range stamp {
				if at := corner.Add(cell); at.In(inner) {
					p.wet[at.Y*p.width+at.X] = true
				}
			}
		}
	}
}

func (p *pool) keepWaves(old *pool) {
	shift := image.Pt(old.left-p.left, old.top-p.top)
	kept := old.awake.Add(shift).Intersect(image.Rect(1, 1, p.width-1, p.height-1))
	for y := kept.Min.Y; y < kept.Max.Y; y++ {
		for x := kept.Min.X; x < kept.Max.X; x++ {
			if i, was := y*p.width+x, (y-shift.Y)*old.width+x-shift.X; p.wet[i] {
				p.level[i], p.speed[i] = old.level[was], old.speed[was]
			}
		}
	}
	p.awake = kept
}

func (g *game) ready() bool {
	if !g.has("water_wet") || len(g.water) == 0 {
		return false
	}
	g.fillPool()
	return g.pool.width > 0
}

func (g *game) stepPool() {
	if g.pool.busy() && g.ready() {
		g.pool.step()
	}
}

func (p *pool) busy() bool { return !p.awake.Empty() || len(p.blasts) > 0 }

func (p *pool) lift(at sim.Vec2, radius, height float32) {
	x0, y0 := at.X/poolCell-float32(p.left)-0.5, at.Y/poolCell-float32(p.top)-0.5
	wide := radius / poolCell
	box := image.Rect(int(x0-2*wide), int(y0-2*wide), int(x0+2*wide)+2, int(y0+2*wide)+2).Intersect(image.Rect(1, 1, p.width-1, p.height-1))
	touched := false
	for y := box.Min.Y; y < box.Max.Y; y++ {
		for x := box.Min.X; x < box.Max.X; x++ {
			if i := y*p.width + x; p.wet[i] {
				far := ((float32(x)-x0)*(float32(x)-x0) + (float32(y)-y0)*(float32(y)-y0)) / (wide * wide)
				p.level[i] += height * float32(math.Exp(-float64(far*2)))
				touched = true
			}
		}
	}
	if touched {
		p.awake = p.awake.Union(box)
	}
}

func rough(x, y int) float32 {
	h := uint32(x)*374761393 + uint32(y)*668265263
	h = (h ^ h>>13) * 1274126177
	return float32((h^h>>16)&0xffff)/0x8000 - 1
}

func chop(x, y, size float32) float32 {
	x, y = x/size, y/size
	left, top := int(math.Floor(float64(x))), int(math.Floor(float64(y)))
	kx, ky := x-float32(left), y-float32(top)
	upper := rough(left, top)*(1-kx) + rough(left+1, top)*kx
	lower := rough(left, top+1)*(1-kx) + rough(left+1, top+1)*kx
	return upper*(1-ky) + lower*ky
}

func (b blast) heave(way sim.Vec2, far float32) float32 {
	weaker := max(0, 1-far/b.reach)
	broken := chop(way.X+b.at.X, way.Y+b.at.Y, 19)
	shiver := chop(way.X+b.at.X, way.Y+b.at.Y, 7) * 0.5 * weaker
	rings := float32(math.Cos(float64(far*2*math.Pi/blastWave+broken*1.4))) * (0.7 + 0.5*broken) * float32(math.Pow(float64(weaker), 1.3))
	return blastPower * (shiver - rings)
}

func (p *pool) pushAll() {
	for i := range p.blasts {
		b := &p.blasts[i]
		before := b.front
		b.front = min(b.reach, max(blastStart, b.front+blastPace))
		box, x0, y0 := p.around(b.at, b.front)
		for y := box.Min.Y; y < box.Max.Y; y++ {
			for x := box.Min.X; x < box.Max.X; x++ {
				if i := y*p.width + x; p.wet[i] {
					way := sim.Vec2{X: (float32(x) - x0) * poolCell, Y: (float32(y) - y0) * poolCell}
					if far := way.Sqr(); far >= before*before && far < b.front*b.front {
						p.level[i] += b.heave(way, way.Len())
					}
				}
			}
		}
		p.awake = p.awake.Union(box)
	}
	p.blasts = slices.DeleteFunc(p.blasts, func(b blast) bool { return b.front >= b.reach })
}

func (p *pool) step() {
	p.pushAll()
	if p.awake.Empty() {
		return
	}
	box := p.awake.Inset(-1).Intersect(image.Rect(1, 1, p.width-1, p.height-1))
	w := p.width
	for y := box.Min.Y; y < box.Max.Y; y++ {
		for i := y*w + box.Min.X; i < y*w+box.Max.X; i++ {
			if !p.wet[i] {
				continue
			}
			h, pull := p.level[i], float32(0)
			if p.wet[i-1] {
				pull += p.level[i-1] - h
			}
			if p.wet[i+1] {
				pull += p.level[i+1] - h
			}
			if p.wet[i-w] {
				pull += p.level[i-w] - h
			}
			if p.wet[i+w] {
				pull += p.level[i+w] - h
			}
			p.speed[i] = (p.speed[i] + pull*rippleStretch) * rippleDamp
		}
	}
	p.awake = image.Rectangle{}
	for y := box.Min.Y; y < box.Max.Y; y++ {
		from, to := -1, 0
		for x := box.Min.X; x < box.Max.X; x++ {
			i := y*w + x
			p.level[i] = (p.level[i] + p.speed[i]) * 0.99
			if h, v := p.level[i], p.speed[i]; h > rippleEnd || h < -rippleEnd || v > rippleEnd || v < -rippleEnd {
				if from < 0 {
					from = x
				}
				to = x + 1
			} else {
				p.level[i], p.speed[i] = h*0.9, v*0.9
			}
		}
		if from >= 0 {
			p.awake = p.awake.Union(image.Rect(from, y, to, y+1))
		}
	}
	if p.awake.Empty() {
		clear(p.level)
		clear(p.speed)
	}
}

func (p *pool) paintSlopes(v *waves, size image.Point) (corner sim.Vec2) {
	view := image.Rect(0, 0, size.X/poolCell+3, size.Y/poolCell+3)
	v.slopes = resized(v.slopes, view.Size())
	left, top := int(math.Floor(float64(v.origin.X/poolCell)))-1, int(math.Floor(float64(v.origin.Y/poolCell)))-1
	corner = sim.Vec2{X: float32(left * poolCell), Y: float32(top * poolCell)}
	shift := image.Pt(p.left-left, p.top-top)
	seen := p.awake.Inset(-2).Intersect(view.Sub(shift)).Intersect(image.Rect(1, 1, p.width-1, p.height-1))
	v.slopes.Clear()
	if p.awake.Empty() || seen.Empty() {
		return corner
	}
	p.pixels = slices.Grow(p.pixels[:0], seen.Dx()*seen.Dy()*4)[:seen.Dx()*seen.Dy()*4]
	clear(p.pixels)
	for y := seen.Min.Y; y < seen.Max.Y; y++ {
		from := y*p.width + seen.Min.X
		level, wet := p.level[from:][:seen.Dx()], p.wet[from:][:seen.Dx()]
		row := p.pixels[(y-seen.Min.Y)*seen.Dx()*4:][:seen.Dx()*4]
		for x, height := range level {
			if wet[x] {
				binary.LittleEndian.PutUint32(row[x*4:], storedHeight(height))
			}
		}
	}
	v.heights = resized(v.heights, view.Size())
	v.heights.Clear()
	v.heights.SubImage(seen.Add(shift)).(*ebiten.Image).WritePixels(p.pixels)
	v.slopes.DrawRectShader(view.Dx(), view.Dy(), v.sloping, &ebiten.DrawRectShaderOptions{
		Blend: ebiten.BlendCopy, Images: [4]*ebiten.Image{v.heights},
	})
	return corner
}

func storedHeight(height float32) uint32 {
	const highest = 2
	h := uint32(int32((height+highest)*(65535.0/(2*highest)) + 0.5))
	if h > 65535 {
		h = 65535
		if height < 0 {
			h = 0
		}
	}
	return h>>8 | h&255<<8 | 255<<24
}

func (p *pool) around(at sim.Vec2, radius float32) (box image.Rectangle, x, y float32) {
	x, y = at.X/poolCell-float32(p.left)-0.5, at.Y/poolCell-float32(p.top)-0.5
	wide := radius/poolCell + 1
	box = image.Rect(int(x-wide), int(y-wide), int(x+wide)+2, int(y+wide)+2)
	return box.Intersect(image.Rect(1, 1, p.width-1, p.height-1)), x, y
}
