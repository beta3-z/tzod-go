package client

import (
	"image"
	"math"
	"slices"

	"tzod/internal/sim"
)

const (
	poolCell      = 2
	rippleStretch = 0.4
	rippleDamp    = 0.976
	rippleEnd     = 0.006
	steepest      = 0.9
	largestPool   = 1 << 21
	blastPace     = 9.6
	blastPower    = 0.34
	blastStart    = 26
	blastWave     = 30
)

type pool struct {
	blocks        int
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
	if p.blocks == len(g.water) {
		return
	}
	const perBlock = block / poolCell
	area := image.Rectangle{}
	for at := range g.water {
		area = area.Union(image.Rect(at[0]-1, at[1]-1, at[0]+2, at[1]+2))
	}
	*p = pool{
		blocks: len(g.water), left: area.Min.X * perBlock, top: area.Min.Y * perBlock,
		width: area.Dx() * perBlock, height: area.Dy() * perBlock, pixels: p.pixels,
	}
	if p.width*p.height > largestPool {
		p.width, p.height = 0, 0
		return
	}
	p.wet = make([]bool, p.width*p.height)
	p.level, p.speed = make([]float32, len(p.wet)), make([]float32, len(p.wet))
	for y := range p.height {
		for x := range p.width {
			center := sim.Vec2{X: (float32(p.left+x) + 0.5) * poolCell, Y: (float32(p.top+y) + 0.5) * poolCell}
			p.wet[y*p.width+x] = g.inWater(center)
		}
	}
}

func (g *game) ready() bool {
	if !g.has("water_wet") || len(g.water) == 0 {
		return false
	}
	g.fillPool()
	return g.pool.width > 0
}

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
	if need := view.Dx() * view.Dy() * 4; len(p.pixels) != need {
		p.pixels = make([]byte, need)
	}
	clear(p.pixels)
	for y := seen.Min.Y; y < seen.Max.Y; y++ {
		for x := seen.Min.X; x < seen.Max.X; x++ {
			i := y*p.width + x
			if !p.wet[i] {
				continue
			}
			height := func(near int) float32 {
				if p.wet[near] {
					return p.level[near]
				}
				return p.level[i]
			}
			w := p.width
			nw, ne, sw, se := height(i-w-1), height(i-w+1), height(i+w-1), height(i+w+1)
			right := (ne + se - nw - sw + 2*(height(i+1)-height(i-1))) / 4
			down := (sw + se - nw - ne + 2*(height(i+w)-height(i-w))) / 4
			at := ((y+shift.Y)*view.Dx() + x + shift.X) * 4
			p.pixels[at], p.pixels[at+1] = slopeByte(right), slopeByte(down)
			p.pixels[at+2] = byte(255 * min(1, abs(right)+abs(down)+abs(p.level[i])*0.5))
			p.pixels[at+3] = 255
		}
	}
	v.slopes.WritePixels(p.pixels)
	return corner
}

func slopeByte(tilt float32) byte {
	part := float32(math.Sqrt(float64(min(1, abs(tilt)/steepest))))
	if tilt < 0 {
		part = -part
	}
	return byte(128 + 127*part)
}

func (p *pool) around(at sim.Vec2, radius float32) (box image.Rectangle, x, y float32) {
	x, y = at.X/poolCell-float32(p.left)-0.5, at.Y/poolCell-float32(p.top)-0.5
	wide := radius/poolCell + 1
	box = image.Rect(int(x-wide), int(y-wide), int(x+wide)+2, int(y+wide)+2)
	return box.Intersect(image.Rect(1, 1, p.width-1, p.height-1)), x, y
}
