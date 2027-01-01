package client

import (
	"image"

	"github.com/hajimehoshi/ebiten/v2"

	"tzod/internal/sim"
)

const (
	upperBarrel = 0.4
	lowerBarrel = 0.6
	barrelLap   = 2
)

type recoil struct {
	sprite                string
	twin                  bool
	depth, jolt           float32
	kick, hold            float64
	returned, whenBoosted float64
}

var recoils = map[sim.Kind]recoil{
	sim.KindAutoCannon: {sprite: "weap_ac", twin: true, depth: 5, kick: 0.02, returned: 0.2, whenBoosted: 0.11},
	sim.KindCannon:     {sprite: "weap_cannon", depth: 7, jolt: 1.5, kick: 0.03, hold: 0.06, returned: 0.55, whenBoosted: 0.55},
	sim.KindPlasma:     {sprite: "weap_plazma", jolt: 1, kick: 0.03, hold: 0.09, returned: 0.28, whenBoosted: 0.28},
	sim.KindBFG:        {sprite: "weap_bfg", jolt: 5, kick: 0.03, hold: 0.08, returned: 0.7, whenBoosted: 0.7},
	sim.KindRipper:     {sprite: "weap_ripper", jolt: 1.6, kick: 0.03, hold: 0.02, returned: 0.3, whenBoosted: 0.3},
	sim.KindRockets:    {sprite: "weap_ak47", jolt: 1.4, kick: 0.02, returned: 0.14, whenBoosted: 0.1},
	sim.KindGauss:      {sprite: "weap_gauss", jolt: 2.5, kick: 0.03, hold: 0.04, returned: 0.5, whenBoosted: 0.5},
}

type barrels [2]float64

const neverShot = -1e6

var barrelsAtRest = barrels{neverShot, neverShot}

func (b *barrels) shot(side float32, now float64) {
	if side >= 0 {
		b[0] = now
	}
	if side <= 0 {
		b[1] = now
	}
}

func (r recoil) at(age float64, boosted bool) float32 {
	returned := r.returned
	if boosted {
		returned = r.whenBoosted
	}
	switch {
	case age < 0 || age >= returned:
		return 0
	case age < r.kick:
		return float32(age / r.kick)
	case age < r.kick+r.hold:
		return 1
	}
	back := (age - r.kick - r.hold) / (returned - r.kick - r.hold)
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

func (g *game) jolted(s sim.BodyState, dir sim.Vec2, r recoil) sim.Vec2 {
	v := g.tanks[s.ID]
	return s.Pos.Sub(dir.Mul(r.jolt * r.at(v.shotAge(s.Weapon, g.clock), v != nil && v.shotBoosted)))
}

func (g *game) drawRecoiling(c *canvas, s sim.BodyState, dir sim.Vec2, r recoil) (pos sim.Vec2) {
	look := c.sprites.get(r.sprite)
	pos = s.Pos
	var back [2]float32
	if v := g.tanks[s.ID]; v != nil && v.shotBy == s.Weapon {
		for i, at := range v.barrels {
			back[i] = r.at(g.clock-at, v.shotBoosted)
		}
		pos = pos.Sub(dir.Mul(r.jolt * max(back[0], back[1])))
		depth := min(r.depth, look.barrels)
		back[0], back[1] = back[0]*depth, back[1]*depth
	}
	under := pos.Add(sim.Vec2{X: 2, Y: 2})
	if back == [2]float32{} {
		c.sprite(r.sprite, 0, shadowTint, under, dir)
		c.sprite(r.sprite, 0, opaque, pos, dir)
		return pos
	}
	drawRecoiled(c, look, shadowTint, under, dir, r.twin, [2]float32{float32(int(back[0])), float32(int(back[1]))}, 0)
	drawRecoiled(c, look, opaque, pos, dir, r.twin, back, barrelLap)
	return pos
}

func drawRecoiled(c *canvas, look *sprite, tone tint, pos, dir sim.Vec2, twin bool, back [2]float32, lap float32) {
	draw := func(x0, y0, x1, y1, shift float32) {
		if p := look.part(sim.Vec2{X: x0, Y: y0 * look.height}, sim.Vec2{X: x1, Y: y1 * look.height}); p != nil {
			c.sized(p, 0, tone, pos.Sub(dir.Mul(shift)), dir, p.width, p.height)
		}
	}
	front := look.barrels
	if twin {
		draw(front+back[0]-lap, 0, look.width, upperBarrel, back[0])
		draw(front+back[1]-lap, lowerBarrel, look.width, 1, back[1])
		draw(front-lap, upperBarrel, look.width, lowerBarrel, 0)
	} else {
		draw(front+back[0]-lap, 0, look.width, 1, back[0])
	}
	draw(0, 0, front, 1, 0)
}
