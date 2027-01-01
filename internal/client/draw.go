package client

import (
	"image"
	"image/color"
	"math"
	"strings"
	"sync"

	"github.com/hajimehoshi/ebiten/v2"

	"tzod/internal/sim"
)

type tint struct{ r, g, b, a float32 }

var (
	opaque     = tint{1, 1, 1, 1}
	shadowTint = tint{0, 0, 0, 0.25}
)

func fade(a float32) tint { return tint{a, a, a, a} }

func subImage(img *ebiten.Image, x, y, w, h float32) *ebiten.Image {
	return img.SubImage(image.Rect(int(x), int(y), int(x+w), int(y+h))).(*ebiten.Image)
}

type canvas struct {
	dst     *ebiten.Image
	sprites sprites
	origin  sim.Vec2
	detail  int
	watch   func(stroke)
}

type stroke struct {
	pos, dir      sim.Vec2
	width, height float32
	tone          tint
}

func (c *canvas) saw(s stroke) {
	if c.watch != nil {
		c.watch(s)
	}
}

func (c *canvas) scale() float64 { return float64(max(1, c.detail)) }

func (c *canvas) size() image.Point { return c.dst.Bounds().Size().Div(max(1, c.detail)) }

func (c *canvas) visible(p sim.Vec2, margin float32) bool {
	size := c.size()
	p = p.Sub(c.origin)
	return p.X > -margin && p.Y > -margin && p.X < float32(size.X)+margin && p.Y < float32(size.Y)+margin
}

func (c *canvas) sprite(name string, frame int, tone tint, pos, dir sim.Vec2) {
	s := c.sprites.get(name)
	c.sized(s, frame, tone, pos, dir, s.width, s.height)
}

func (c *canvas) sized(s *sprite, frame int, tone tint, pos, dir sim.Vec2, width, height float32) {
	c.saw(stroke{pos, dir, width, height, tone})
	if !c.visible(pos, max(width, height)) {
		return
	}
	img := s.frames[max(0, min(frame, len(s.frames)-1))]
	size := img.Bounds().Size()
	sx, sy := width/float32(size.X), height/float32(size.Y)
	px, py := s.pivot.X*width/s.width, s.pivot.Y*height/s.height
	pos = pos.Sub(c.origin)

	op := &ebiten.DrawImageOptions{}
	op.GeoM.SetElement(0, 0, float64(sx*dir.X))
	op.GeoM.SetElement(0, 1, float64(-sy*dir.Y))
	op.GeoM.SetElement(1, 0, float64(sx*dir.Y))
	op.GeoM.SetElement(1, 1, float64(sy*dir.X))
	op.GeoM.SetElement(0, 2, float64(pos.X-px*dir.X+py*dir.Y))
	op.GeoM.SetElement(1, 2, float64(pos.Y-px*dir.Y-py*dir.X))
	op.GeoM.Scale(c.scale(), c.scale())
	op.ColorScale.Scale(tone.r, tone.g, tone.b, tone.a)
	op.Filter = filterFor(s, float64(sx)*c.scale(), dir.X*dir.Y != 0)
	c.dst.DrawImage(img, op)
}

func filterFor(s *sprite, enlarged float64, turned bool) ebiten.Filter {
	whole := enlarged >= 1 && enlarged == math.Trunc(enlarged)
	switch {
	case s.smooth || enlarged < 1 || turned && enlarged == 1:
		return ebiten.FilterLinear
	case turned || !whole:
		return ebiten.FilterPixelated
	}
	return ebiten.FilterNearest
}

func (c *canvas) indicator(name string, pos sim.Vec2, value float32) {
	s := c.sprites.get(name)
	value = max(0, min(1, value))
	img := subImageLeft(s.frames[0], value)
	if img == nil {
		return
	}
	op := &ebiten.DrawImageOptions{}
	p := pos.Sub(c.origin).Sub(s.pivot)
	op.GeoM.Translate(math.Round(float64(p.X)), math.Round(float64(p.Y)))
	op.GeoM.Scale(c.scale(), c.scale())
	c.dst.DrawImage(img, op)
}

func (c *canvas) magazine(name string, pos sim.Vec2, left float32) {
	const rounds, barrels, size, step = 30, 2, 2, 3
	const width = (rounds/barrels-1)*step + size
	img := c.sprites.get(name).frames[0]
	at := img.Bounds().Min.Add(image.Pt(0, 1))
	round := img.SubImage(image.Rectangle{Min: at, Max: at.Add(image.Pt(size, size))}).(*ebiten.Image)
	corner := pos.Sub(c.origin).Sub(sim.Vec2{X: width / 2})
	full := int(max(0, min(1, left))*rounds + 0.5)
	for i := range rounds {
		op := &ebiten.DrawImageOptions{}
		op.GeoM.Translate(math.Round(float64(corner.X))+float64(i/barrels*step), math.Round(float64(corner.Y))+float64(i%barrels*step))
		op.GeoM.Scale(c.scale(), c.scale())
		if i >= full {
			op.ColorScale.ScaleAlpha(0.25)
		}
		c.dst.DrawImage(round, op)
	}
}

func subImageLeft(img *ebiten.Image, part float32) *ebiten.Image {
	r := img.Bounds()
	r.Max.X = r.Min.X + int(float32(r.Dx())*part+0.5)
	if r.Empty() {
		return nil
	}
	return img.SubImage(r).(*ebiten.Image)
}

func (c *canvas) inSight(left, top, right, bottom float32) (x0, y0, x1, y1 float32) {
	view := c.size()
	return max(left, c.origin.X), max(top, c.origin.Y),
		min(right, c.origin.X+float32(view.X)), min(bottom, c.origin.Y+float32(view.Y))
}

func (c *canvas) pixels(x0, y0, x1, y1 float32) image.Rectangle {
	k := c.scale()
	at := func(v, origin float32) int { return int(math.Ceil(float64(v-origin) * k)) }
	return image.Rect(at(x0, c.origin.X), at(y0, c.origin.Y), at(x1, c.origin.X), at(y1, c.origin.Y))
}

func (c *canvas) tile(name string, left, top, right, bottom float32) {
	s, k := c.sprites.get(name), c.scale()
	img := s.frames[0]
	x0, y0, x1, y1 := c.inSight(left, top, right, bottom)
	if x0 >= x1 || y0 >= y1 {
		return
	}
	area := c.dst.SubImage(c.pixels(x0, y0, x1, y1)).(*ebiten.Image)
	w, h := float64(s.width), float64(s.height)
	enlarged := w / float64(img.Bounds().Dx()) * k
	for y := math.Floor(float64(y0)/h) * h; y < float64(y1); y += h {
		for x := math.Floor(float64(x0)/w) * w; x < float64(x1); x += w {
			op := &ebiten.DrawImageOptions{Filter: filterFor(s, enlarged, false)}
			op.GeoM.Scale(enlarged, enlarged)
			op.GeoM.Translate((x-float64(c.origin.X))*k, (y-float64(c.origin.Y))*k)
			area.DrawImage(img, op)
		}
	}
}

func (c *canvas) line(name string, tone tint, from, to sim.Vec2, phase float32) {
	s := c.sprites.get(name)
	img := s.frames[0]
	b := img.Bounds()
	way := to.Sub(from)
	c.saw(stroke{from, way, phase, 0, tone})
	length := way.Len()
	if length < 1 {
		return
	}
	dir := way.Mul(1 / length)
	w := float32(b.Dx())
	for at := -float32(math.Mod(float64(phase), float64(w))); at < length; at += w {
		x0, x1 := max(0, -at), min(w, length-at)
		part := img.SubImage(image.Rect(b.Min.X+int(x0), b.Min.Y, b.Min.X+int(math.Ceil(float64(x1))), b.Max.Y)).(*ebiten.Image)
		op := &ebiten.DrawImageOptions{Filter: ebiten.FilterLinear}
		op.GeoM.Translate(0, -float64(b.Dy())/2)
		op.GeoM.Rotate(float64(dir.Angle()))
		p := from.Add(dir.Mul(at + x0)).Sub(c.origin)
		op.GeoM.Translate(float64(p.X), float64(p.Y))
		op.GeoM.Scale(c.scale(), c.scale())
		op.ColorScale.Scale(tone.r, tone.g, tone.b, tone.a)
		c.dst.DrawImage(part, op)
	}
}

type align int

const (
	alignLeft align = iota
	alignCenter
	alignRight
)

func drawTextAt(dst *ebiten.Image, scale float64, font *sprite, text string, x, y float32, a align, tone tint) {
	x -= textWidth(font, text) * float32(a) / 2
	x, y = float32(math.Round(float64(x))), float32(math.Round(float64(y)))
	if font.shadow {
		drawLetters(dst, scale, font, text, x+1, y+1, tint{0, 0, 0, tone.a})
	}
	drawLetters(dst, scale, font, text, x, y, tone)
}

func drawLetters(dst *ebiten.Image, scale float64, font *sprite, text string, x, y float32, tone tint) {
	k := float64(font.width) / float64(font.frames[0].Bounds().Dx()) * scale
	for _, r := range text {
		frame := cp1251(r) - font.leadChar
		if frame >= 0 && frame < len(font.frames) {
			op := &ebiten.DrawImageOptions{Filter: filterFor(font, k, false)}
			op.GeoM.Scale(k, k)
			op.GeoM.Translate(float64(x)*scale, float64(y)*scale)
			op.ColorScale.Scale(tone.r, tone.g, tone.b, tone.a)
			dst.DrawImage(font.frames[frame], op)
		}
		x += font.advance(frame)
	}
}

func (s *sprite) advance(frame int) float32 {
	if frame >= 0 && frame < len(s.advances) {
		return s.advances[frame]
	}
	return s.width - 1
}

func textWidth(font *sprite, text string) (width float32) {
	for _, r := range text {
		width += font.advance(cp1251(r) - font.leadChar)
	}
	return width
}

func (c *canvas) write(font *sprite, text string, x, y float32, a align, tone tint) {
	drawTextAt(c.dst, c.scale(), font, text, x, y, a, tone)
}

func (c *canvas) fill(r rect, tone tint) {
	k, img := float32(c.scale()), whitePixel()
	op := &ebiten.DrawImageOptions{}
	op.GeoM.Scale(float64(r.w*k)/3, float64(r.h*k)/3)
	op.GeoM.Translate(float64(r.x*k), float64(r.y*k))
	op.ColorScale.Scale(tone.r*tone.a, tone.g*tone.a, tone.b*tone.a, tone.a)
	c.dst.DrawImage(img, op)
}

func (c *canvas) text(font *sprite, text string, pos sim.Vec2, a align, tone tint) {
	p := pos.Sub(c.origin)
	c.write(font, text, p.X, p.Y, a, tone)
}

func cp1251(r rune) int {
	switch {
	case r < 0x80:
		return int(r)
	case r >= 'А' && r <= 'я':
		return int(r-'А') + 0xc0
	case r == 'ё':
		return 0xb8
	case r == 'Ё':
		return 0xa8
	case r == '«':
		return 0xab
	case r == '»':
		return 0xbb
	case strings.ContainsRune("–—", r):
		return '-'
	}
	return '?'
}

type lights struct {
	img      *ebiten.Image
	origin   sim.Vec2
	vertices []ebiten.Vertex
	indices  []uint16
}

var whitePixel = sync.OnceValue(func() *ebiten.Image {
	img := ebiten.NewImage(3, 3)
	img.Fill(color.White)
	return img
})

func (l *lights) begin(size image.Point, origin sim.Vec2) {
	if l.img == nil || l.img.Bounds().Size() != size {
		if l.img != nil {
			l.img.Deallocate()
		}
		l.img = ebiten.NewImage(size.X, size.Y)
	}
	l.img.Clear()
	l.origin = origin
}

func (l *lights) fan(center sim.Vec2, intensity float32, edge []sim.Vec2) {
	size := l.img.Bounds().Size()
	inside := false
	first := uint16(len(l.vertices))
	add := func(p sim.Vec2, a float32) {
		p = p.Sub(l.origin)
		l.vertices = append(l.vertices, ebiten.Vertex{
			DstX: p.X, DstY: p.Y, SrcX: 1, SrcY: 1, ColorR: a, ColorG: a, ColorB: a, ColorA: a,
		})
		inside = inside || p.X > -600 && p.Y > -600 && p.X < float32(size.X)+600 && p.Y < float32(size.Y)+600
	}
	add(center, min(1, intensity))
	for _, p := range edge {
		add(p, 0)
	}
	if !inside {
		l.vertices = l.vertices[:first]
		return
	}
	n := uint16(len(edge))
	for i := range n {
		l.indices = append(l.indices, first, first+1+i, first+1+(i+1)%n)
	}
	if len(l.vertices) > 60000 {
		l.flush()
	}
}

func (l *lights) flush() {
	op := &ebiten.DrawTrianglesOptions{Blend: ebiten.BlendLighter}
	if len(l.indices) > 0 {
		l.img.DrawTriangles(l.vertices, l.indices, whitePixel(), op)
	}
	l.vertices, l.indices = l.vertices[:0], l.indices[:0]
}

const lightEdges = 24

func (l *lights) point(pos sim.Vec2, radius, intensity float32) {
	l.spot(pos, sim.Vec2{X: 1}, radius, intensity, 0, 1)
}

func (l *lights) spot(pos, dir sim.Vec2, radius, intensity, offset, aspect float32) {
	var edge [lightEdges]sim.Vec2
	for i := range edge {
		d := sim.Direction(float32(i) * 2 * math.Pi / lightEdges)
		edge[i] = pos.Add(sim.Vec2{X: offset + radius*d.X, Y: radius * d.Y * aspect}.Rotate(dir))
	}
	l.fan(pos, intensity, edge[:])
}

func (l *lights) beam(from, to sim.Vec2, radius, intensity float32) {
	way := to.Sub(from)
	for at, length := float32(0), way.Len(); at <= length; at += radius / 2 {
		l.point(from.Add(way.Mul(at/max(length, 1))), radius, intensity/2)
	}
}

func (l *lights) apply(c *canvas) {
	op := &ebiten.DrawImageOptions{Filter: ebiten.FilterLinear, Blend: ebiten.Blend{
		BlendFactorSourceRGB:        ebiten.BlendFactorZero,
		BlendFactorSourceAlpha:      ebiten.BlendFactorZero,
		BlendFactorDestinationRGB:   ebiten.BlendFactorSourceColor,
		BlendFactorDestinationAlpha: ebiten.BlendFactorOne,
		BlendOperationRGB:           ebiten.BlendOperationAdd,
		BlendOperationAlpha:         ebiten.BlendOperationAdd,
	}}
	op.GeoM.Scale(c.scale(), c.scale())
	c.dst.DrawImage(l.img, op)
}
