package client

import (
	"image"
	"math"

	"github.com/hajimehoshi/ebiten/v2"

	"tzod/internal/sim"
)

type canopy struct {
	img *ebiten.Image
	any bool
}

func (g *game) prepareCanopy(size image.Point, origin sim.Vec2, detail int) {
	k := &g.assets.canopy
	k.any = false
	if !g.has("wood_crown") || len(g.wood) == 0 {
		return
	}
	k.img = resized(k.img, size.Mul(max(1, detail)))
	c := &canvas{dst: k.img, sprites: g.assets.sprites, origin: origin, detail: detail}
	from, to := blockAt(origin), blockAt(origin.Add(sim.Vec2{X: float32(size.X), Y: float32(size.Y)}))
	for y := from[1] - 1; y <= to[1]+1; y++ {
		for x := from[0] - 1; x <= to[0]+1; x++ {
			if at := [2]int{x, y}; g.wood[at] {
				if !k.any {
					k.img.Clear()
					k.any = true
				}
				g.drawWood(c, at, middleOf(at), "wood", opaque)
			}
		}
	}
	if !k.any {
		return
	}
	area := rect{origin.X, origin.Y, float32(size.X), float32(size.Y)}
	c.patternOn(ebiten.BlendSourceAtop, "wood_crown", area, sim.Vec2{}, 1, opaque)
	sway := sim.Vec2{X: float32(math.Sin(g.clock*0.5)) * 9, Y: float32(math.Sin(g.clock*0.37)) * 6}
	c.patternOn(ebiten.BlendSourceAtop, "wood_light", area, sway, 1, opaque)
}
