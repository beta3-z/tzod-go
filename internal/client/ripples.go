package client

import (
	"image"
	"math"
	"slices"

	"github.com/hajimehoshi/ebiten/v2"

	"tzod/internal/sim"
)

const (
	poolCell      = 2
	rippleStretch = 0.24
	rippleDamp    = 0.976
	rippleEnd     = 0.006
	rippleLight   = 1.6
	crestLight    = 4.5
	crestFloor    = 0.035
	swingTicks    = 11
	swingCount    = 3
	largestPool   = 1 << 21
	blastPace     = 5.5
	frothFade     = 0.972
	frothEnd      = 0.03
)

type pool struct {
	blocks        int
	left, top     int
	width, height int
	wet           []bool
	level, speed  []float32
	froth         []float32
	frothy        image.Rectangle
	blasts        []blast
	veil          *ebiten.Image
	awake         image.Rectangle
	img           *ebiten.Image
	pixels        []byte
	swings        []swing
}

type blast struct {
	at           sim.Vec2
	reach, front float32
}

type swing struct {
	at            sim.Vec2
	radius, power float32
	age           int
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
		width: area.Dx() * perBlock, height: area.Dy() * perBlock, img: p.img, veil: p.veil, pixels: p.pixels,
	}
	if p.width*p.height > largestPool {
		p.width, p.height = 0, 0
		return
	}
	p.wet = make([]bool, p.width*p.height)
	p.level, p.speed, p.froth = make([]float32, len(p.wet)), make([]float32, len(p.wet)), make([]float32, len(p.wet))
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

func (g *game) splash(at sim.Vec2, radius, power float32) {
	if g.ready() {
		g.pool.swings = append(g.pool.swings, swing{at: at, radius: radius, power: power})
	}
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

func (s swing) height() float32 {
	part := float64(s.age) / (swingTicks * swingCount)
	return s.power * float32(math.Sin(float64(s.age)*2*math.Pi/swingTicks)*(1-0.6*part))
}

func (p *pool) swingAll() {
	for i := range p.swings {
		s := &p.swings[i]
		p.lift(s.at, s.radius, s.height())
		s.age++
	}
	p.swings = slices.DeleteFunc(p.swings, func(s swing) bool { return s.age >= swingTicks*swingCount })
}

func (p *pool) step() {
	p.stepFroth()
	p.swingAll()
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

func (p *pool) draw(c *canvas) {
	size := c.size()
	corner := image.Pt(int(math.Floor(float64(c.origin.X/poolCell)))-1, int(math.Floor(float64(c.origin.Y/poolCell)))-1)
	view := image.Rect(0, 0, size.X/poolCell+3, size.Y/poolCell+3)
	seen := p.awake.Inset(-2).Intersect(view.Add(corner).Sub(image.Pt(p.left, p.top))).Intersect(image.Rect(1, 1, p.width-1, p.height-1))
	if p.awake.Empty() || seen.Empty() {
		return
	}
	p.img = resized(p.img, view.Size())
	if need := view.Dx() * view.Dy() * 4; len(p.pixels) != need {
		p.pixels = make([]byte, need)
	}
	clear(p.pixels)
	shift := image.Pt(p.left, p.top).Sub(corner)
	for y := seen.Min.Y; y < seen.Max.Y; y++ {
		for x := seen.Min.X; x < seen.Max.X; x++ {
			i := y*p.width + x
			if !p.wet[i] {
				continue
			}
			slope := func(near int) float32 {
				if p.wet[near] {
					return p.level[near]
				}
				return p.level[i]
			}
			tilt := slope(i+1) - slope(i-1) + slope(i+p.width) - slope(i-p.width)
			shine := max(0, tilt*rippleLight+p.level[i]*crestLight-crestFloor)
			bright := byte(255 * (1 - math.Exp(-float64(shine))))
			at := ((y+shift.Y)*view.Dx() + x + shift.X) * 4
			p.pixels[at], p.pixels[at+1], p.pixels[at+2], p.pixels[at+3] = bright, bright, bright, bright
		}
	}
	p.img.WritePixels(p.pixels)
	op := &ebiten.DrawImageOptions{Filter: ebiten.FilterLinear, Blend: ebiten.BlendLighter}
	op.GeoM.Scale(poolCell, poolCell)
	op.GeoM.Translate(float64(corner.X*poolCell)-float64(c.origin.X), float64(corner.Y*poolCell)-float64(c.origin.Y))
	op.GeoM.Scale(c.scale(), c.scale())
	c.dst.DrawImage(p.img, op)
}

func (p *pool) around(at sim.Vec2, radius float32) (box image.Rectangle, x, y float32) {
	x, y = at.X/poolCell-float32(p.left)-0.5, at.Y/poolCell-float32(p.top)-0.5
	wide := radius/poolCell + 1
	box = image.Rect(int(x-wide), int(y-wide), int(x+wide)+2, int(y+wide)+2)
	return box.Intersect(image.Rect(1, 1, p.width-1, p.height-1)), x, y
}

func (p *pool) whip(at sim.Vec2, from, to, amount float32) {
	const soft = 9
	box, x0, y0 := p.around(at, to+soft)
	for y := box.Min.Y; y < box.Max.Y; y++ {
		for x := box.Min.X; x < box.Max.X; x++ {
			i := y*p.width + x
			if !p.wet[i] {
				continue
			}
			far := poolCell * float32(math.Hypot(float64(float32(x)-x0), float64(float32(y)-y0)))
			if far < from-soft {
				continue
			}
			edge := min(1, max(0, (to+soft-far)/soft))
			p.froth[i] = max(p.froth[i], amount*edge)
		}
	}
	p.frothy = p.frothy.Union(box)
}

func (p *pool) stepFroth() {
	for i := range p.blasts {
		b := &p.blasts[i]
		next := min(b.reach, b.front+blastPace)
		part := next / b.reach
		p.whip(b.at, b.front, next, 1.25*(1-part*part)+0.18*(1-part))
		b.front = next
	}
	p.blasts = slices.DeleteFunc(p.blasts, func(b blast) bool { return b.front >= b.reach })
	box := p.frothy
	p.frothy = image.Rectangle{}
	for y := box.Min.Y; y < box.Max.Y; y++ {
		from, to := -1, 0
		for x := box.Min.X; x < box.Max.X; x++ {
			i := y*p.width + x
			if p.froth[i] *= frothFade; p.froth[i] < frothEnd {
				p.froth[i] = 0
				continue
			}
			if from < 0 {
				from = x
			}
			to = x + 1
		}
		if from >= 0 {
			p.frothy = p.frothy.Union(image.Rect(from, y, to, y+1))
		}
	}
}

func (p *pool) drawVeil(c *canvas) bool {
	size := c.size()
	corner := image.Pt(int(math.Floor(float64(c.origin.X/poolCell)))-1, int(math.Floor(float64(c.origin.Y/poolCell)))-1)
	view := image.Rect(0, 0, size.X/poolCell+3, size.Y/poolCell+3)
	shift := image.Pt(p.left, p.top).Sub(corner)
	seen := p.frothy.Intersect(view.Sub(shift))
	if seen.Empty() {
		return false
	}
	p.veil = resized(p.veil, view.Size())
	pixels := make([]byte, view.Dx()*view.Dy()*4)
	for i := range pixels {
		pixels[i] = 255
	}
	for y := seen.Min.Y; y < seen.Max.Y; y++ {
		for x := seen.Min.X; x < seen.Max.X; x++ {
			missing := byte(255 * (1 - min(1, p.froth[y*p.width+x])))
			at := ((y+shift.Y)*view.Dx() + x + shift.X) * 4
			pixels[at], pixels[at+1], pixels[at+2] = missing, missing, missing
		}
	}
	p.veil.WritePixels(pixels)
	op := &ebiten.DrawImageOptions{Filter: ebiten.FilterLinear, Blend: ebiten.Blend{
		BlendFactorSourceRGB: ebiten.BlendFactorOne, BlendFactorSourceAlpha: ebiten.BlendFactorZero,
		BlendFactorDestinationRGB: ebiten.BlendFactorOne, BlendFactorDestinationAlpha: ebiten.BlendFactorOne,
		BlendOperationRGB: ebiten.BlendOperationReverseSubtract, BlendOperationAlpha: ebiten.BlendOperationAdd,
	}}
	op.GeoM.Scale(poolCell, poolCell)
	op.GeoM.Translate(float64(corner.X*poolCell)-float64(c.origin.X), float64(corner.Y*poolCell)-float64(c.origin.Y))
	op.GeoM.Scale(c.scale(), c.scale())
	c.dst.DrawImage(p.veil, op)
	return true
}
