package client

import (
	"image"
	"math"

	"github.com/hajimehoshi/ebiten/v2"

	"tzod/internal/sim"
)

const (
	recoilDepth   = 5
	recoilKick    = 0.02
	recoilTime    = 0.2
	recoilBoosted = 0.11

	upperBarrel = 0.4
	lowerBarrel = 0.6
	barrelLap   = 2
)

type barrels [2]float64

var barrelsAtRest = barrels{math.Inf(-1), math.Inf(-1)}

func (b *barrels) shot(side float32, now float64) {
	if side <= 0 {
		b[0] = now
	}
	if side >= 0 {
		b[1] = now
	}
}

func recoil(age float64, boosted bool) float32 {
	length := recoilTime
	if boosted {
		length = recoilBoosted
	}
	switch {
	case age < 0 || age >= length:
		return 0
	case age < recoilKick:
		return float32(age / recoilKick)
	}
	back := (age - recoilKick) / (length - recoilKick)
	return float32((1 - back) * (1 - back) * (1 + 2*back))
}

func (s *sprite) part(from, to sim.Vec2) *sprite {
	img := s.frames[0]
	bounds := img.Bounds()
	kx, ky := float32(bounds.Dx())/s.width, float32(bounds.Dy())/s.height
	area := image.Rect(int(from.X*kx), int(from.Y*ky), int(to.X*kx), int(to.Y*ky)).Add(bounds.Min).Intersect(bounds)
	if area.Empty() {
		return nil
	}
	p := *s
	p.frames = []*ebiten.Image{img.SubImage(area).(*ebiten.Image)}
	p.width, p.height = float32(area.Dx())/kx, float32(area.Dy())/ky
	p.pivot = s.pivot.Sub(sim.Vec2{X: float32(area.Min.X-bounds.Min.X) / kx, Y: float32(area.Min.Y-bounds.Min.Y) / ky})
	return &p
}

func (g *game) drawAutoCannon(c *canvas, s sim.BodyState, dir sim.Vec2) {
	const name = "weap_ac"
	look := c.sprites.get(name)
	under := s.Pos.Add(sim.Vec2{X: 2, Y: 2})
	var back [2]float32
	if v := g.tanks[s.ID]; v != nil && look.barrels > 0 {
		for i, at := range v.barrels {
			back[i] = recoilDepth * recoil(g.clock-at, v.shotBoosted)
		}
	}
	if back == [2]float32{} {
		c.sprite(name, 0, shadowTint, under, dir)
		c.sprite(name, 0, opaque, s.Pos, dir)
		return
	}
	drawRecoiled(c, look, shadowTint, under, dir, [2]float32{float32(int(back[0])), float32(int(back[1]))}, 0)
	drawRecoiled(c, look, opaque, s.Pos, dir, back, barrelLap)
}

func drawRecoiled(c *canvas, look *sprite, tone tint, pos, dir sim.Vec2, back [2]float32, lap float32) {
	draw := func(x0, y0, x1, y1, shift float32) {
		if p := look.part(sim.Vec2{X: x0, Y: y0 * look.height}, sim.Vec2{X: x1, Y: y1 * look.height}); p != nil {
			c.sized(p, 0, tone, pos.Sub(dir.Mul(shift)), dir, p.width, p.height)
		}
	}
	front := look.barrels
	draw(front+back[0]-lap, 0, look.width, upperBarrel, back[0])
	draw(front+back[1]-lap, lowerBarrel, look.width, 1, back[1])
	draw(front-lap, upperBarrel, look.width, lowerBarrel, 0)
	draw(0, 0, front, 1, 0)
}
