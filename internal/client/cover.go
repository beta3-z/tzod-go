package client

import (
	"math"
	"sync"

	"github.com/hajimehoshi/ebiten/v2"

	"tzod/internal/sim"
)

const (
	coverSide   = 96
	coverKept   = 12
	ditherSteps = 4
)

var dither = [ditherSteps][ditherSteps]int{{0, 8, 2, 10}, {12, 4, 14, 6}, {3, 11, 1, 9}, {15, 7, 13, 5}}

var ditherPicture = sync.OnceValue(func() *ebiten.Image {
	const side = coverSide + ditherSteps
	pixels := make([]byte, side*side*4)
	for y := range side {
		for x := range side {
			if dither[y%ditherSteps][x%ditherSteps] < coverKept {
				for i := range 4 {
					pixels[(y*side+x)*4+i] = 255
				}
			}
		}
	}
	img := ebiten.NewImage(side, side)
	img.WritePixels(pixels)
	return img
})

type cover struct {
	img    *ebiten.Image
	origin sim.Vec2
	tank   uint32
}

func (g *game) underWood(p sim.Vec2) bool {
	const around = 24
	for _, d := range [5]sim.Vec2{{}, {X: around}, {X: -around}, {Y: around}, {Y: -around}} {
		if g.wood[blockAt(p.Add(d))] {
			return true
		}
	}
	return false
}

func (g *game) prepareCover() {
	v := &g.assets.cover
	v.tank = 0
	s, ok := g.bodies[g.own.ID]
	if !g.alive || !ok || s.PlayerID != g.me {
		return
	}
	if s = g.bodyNow(s); !g.underWood(s.Pos) {
		return
	}
	if v.img == nil {
		v.img = ebiten.NewImage(coverSide, coverSide)
	}
	v.img.Clear()
	corner := func(x float32) float32 { return float32(math.Floor(float64(x))) - coverSide/2 }
	v.origin, v.tank = sim.Vec2{X: corner(s.Pos.X), Y: corner(s.Pos.Y)}, s.ID
	c := &canvas{dst: v.img, sprites: g.assets.sprites, origin: v.origin}
	g.drawTank(c, s)
	g.drawGun(c, s)
	op := &ebiten.DrawImageOptions{Blend: ebiten.BlendDestinationIn}
	shift := func(x float32) float64 { return -float64(((int(x) % ditherSteps) + ditherSteps) % ditherSteps) }
	op.GeoM.Translate(shift(v.origin.X), shift(v.origin.Y))
	v.img.DrawImage(ditherPicture(), op)
}

func (g *game) drawCovered(c *canvas, bodies []sim.BodyState) {
	v := &g.assets.cover
	if v.tank == 0 {
		return
	}
	at := v.origin.Sub(c.origin)
	op := &ebiten.DrawImageOptions{}
	op.GeoM.Translate(float64(at.X), float64(at.Y))
	c.dst.DrawImage(v.img, op)
	for _, s := range bodies {
		if s.ID == v.tank {
			g.drawLabels(c, s)
		}
	}
}
