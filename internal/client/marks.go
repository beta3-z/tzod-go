package client

import (
	"slices"

	"github.com/hajimehoshi/ebiten/v2"

	"tzod/internal/sim"
)

const (
	attention = 512
	mostMarks = 12000
	tidyEvery = 0.5
)

type trace struct {
	particle
	born float64
}

func (f *effects) near(p sim.Vec2, margin float32) bool {
	return f.sight.Empty() ||
		p.X > float32(f.sight.Min.X)-margin && p.X < float32(f.sight.Max.X)+margin &&
			p.Y > float32(f.sight.Min.Y)-margin && p.Y < float32(f.sight.Max.Y)+margin
}

func (p *particle) stays() bool {
	return p.layer == layerGround && p.vel == (sim.Vec2{}) && p.spin == 0 && p.grow == 0 && p.age >= 0
}

func (f *effects) leave(p particle) {
	if len(f.marks) >= mostMarks {
		f.forgetMarks()
	}
	f.marks = append(f.marks, trace{particle: p, born: f.clock - float64(p.age)})
}

func (f *effects) forgetMarks() {
	old := f.marks[:mostMarks/2]
	kept := slices.DeleteFunc(slices.Clone(old), func(m trace) bool { return !f.near(m.pos, attention) })
	if len(kept) == len(old) {
		kept = kept[mostMarks/4:]
	}
	f.marks = slices.Replace(f.marks, 0, len(old), kept...)
}

func (f *effects) stepMarks(dt float32) {
	f.clock += float64(dt)
	if f.clock < f.tidyAt {
		return
	}
	f.tidyAt = f.clock + tidyEvery
	f.marks = slices.DeleteFunc(f.marks, func(m trace) bool { return m.ageAt(f.clock) >= m.life })
}

func (m *trace) ageAt(clock float64) float32 { return float32(clock - m.born) }

func (f *effects) draw(c *canvas, l layer) {
	b := &f.batch
	if l == layerGround {
		for i := range f.marks {
			m := &f.marks[i]
			if age := m.ageAt(f.clock); age < m.life && c.visible(m.pos, 128) {
				m.age = age
				b.particle(c, &m.particle)
			}
		}
	}
	for i := range f.particles {
		if p := &f.particles[i]; p.layer == l && p.age >= 0 && c.visible(p.pos, 128) {
			b.particle(c, p)
		}
	}
	b.flush(c)
}

type batch struct {
	quads
	filter ebiten.Filter
}

func (b *batch) particle(c *canvas, p *particle) {
	s := c.sprites.get(p.sprite)
	frame, tone, dir, w, h := p.look(s)
	c.saw(stroke{p.pos, dir, w, h, tone})
	if !c.visible(p.pos, max(w, h)) {
		return
	}
	enlarged := float64(w/float32(s.frames[0].Bounds().Dx())) * c.scale()
	filter := filterFor(s, enlarged, dir.X*dir.Y != 0)
	if b.sheet != s.sheet || b.filter != filter {
		b.flush(c)
		b.sheet, b.filter = s.sheet, filter
	}
	b.add(c, s, frame, p.pos, dir, w, h)
	for i := len(b.vertices) - 4; i < len(b.vertices); i++ {
		v := &b.vertices[i]
		v.ColorR, v.ColorG, v.ColorB, v.ColorA = tone.r, tone.g, tone.b, tone.a
	}
}

func (b *batch) flush(c *canvas) {
	if b.sheet != nil && len(b.indices) > 0 {
		c.dst.DrawTriangles32(b.vertices, b.indices, b.sheet, &ebiten.DrawTrianglesOptions{
			Filter: b.filter, ColorScaleMode: ebiten.ColorScaleModePremultipliedAlpha,
		})
	}
	b.clear()
}

func (p *particle) look(s *sprite) (frame int, tone tint, dir sim.Vec2, w, h float32) {
	_, landed := p.flight()
	state, turned := p.age/p.life, p.age
	tone = opaque
	if p.fade {
		tone = fade((1 - state) * (1 - p.faint))
	}
	if landed {
		turned = p.life - p.rest
		tone = fade(min(1, (p.life-p.age)/p.rest*3))
	}
	if frame = p.frame; frame < 0 {
		frame = int(float32(len(s.frames)) * state)
	}
	if dir = p.dir; p.spin != 0 {
		dir = dir.Rotate(sim.Direction(p.spin * turned))
	}
	w, h = s.width, s.height
	if p.size > 0 {
		side := p.size + p.grow*(1-(1-state)*(1-state))
		w, h = side, side
	}
	return frame, tone, dir, w, h * (1 + p.widen)
}
