package client

import (
	"math"

	"github.com/hajimehoshi/ebiten/v2"

	"tzod/internal/mapfile"
	"tzod/internal/sim"
)

// Pictures of maps are drawn by the game when they are needed for the first
// time, one in a frame.

const (
	previewWidth  = 256
	previewHeight = 192
)

type previews struct {
	pictures map[string]*ebiten.Image // nil values are broken maps
	busy     bool                     // one has been drawn in this frame
	buffer   *ebiten.Image
}

// preview returns the picture of a map, or nil if there is none yet.
func (a *assets) preview(name string) *ebiten.Image {
	p := &a.previews
	if img, ok := p.pictures[name]; ok || p.busy {
		return img
	}
	p.busy = true
	if p.pictures == nil {
		p.pictures = map[string]*ebiten.Image{}
	}
	p.pictures[name] = nil
	if data, err := a.readMap(name); err == nil {
		if m, err := mapfile.Parse(data); err == nil && m.Attrs["width"].Int > 0 && m.Attrs["height"].Int > 0 {
			p.pictures[name] = a.drawPreview(m)
		}
	}
	return p.pictures[name]
}

func (a *assets) drawPreview(m *mapfile.Map) *ebiten.Image {
	e := &editor{ui: ui{assets: a}}
	e.load("", m)
	e.refresh()
	left, top, right, bottom := e.doc.bounds()
	k := min(previewWidth/(right-left), previewHeight/(bottom-top))
	img := ebiten.NewImage(max(1, int((right-left)*k)), max(1, int((bottom-top)*k)))

	// A map may be larger than any picture can be, so draw it by parts.
	const part = 1024
	p := &a.previews
	if p.buffer == nil {
		p.buffer = ebiten.NewImage(part, part)
	}
	for y := top; y < bottom; y += part {
		for x := left; x < right; x += part {
			e.view.camera = sim.Vec2{X: x + part/2, Y: y + part/2}
			e.view.draw(p.buffer)
			w, h := min(part, right-x), min(part, bottom-y)
			op := &ebiten.DrawImageOptions{Filter: ebiten.FilterLinear}
			op.GeoM.Scale(float64(k), float64(k))
			op.GeoM.Translate(math.Round(float64((x-left)*k)), math.Round(float64((y-top)*k)))
			img.DrawImage(subImage(p.buffer, 0, 0, w, h), op)
		}
	}
	return img
}
