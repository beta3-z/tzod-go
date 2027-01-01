package client

import (
	"math"

	"tzod/internal/sim"
)

const (
	minigunFrames = 8
	minigunTurn   = 18
	minigunStart  = 0.25
	minigunCoast  = 1.3
	minigunHeat   = 1.8
	minigunCool   = 2.8
	minigunShake  = 0.8
	smokeAbove    = 0.45
	smokeApart    = 0.06
)

var barrelHeat = tint{1, 0.36, 0.05, 0.65}

type minigun struct {
	phase, speed, heat, smoke float32
}

func (m *minigun) step(firing bool, dt float32) {
	if firing {
		m.speed = min(1, m.speed+dt/minigunStart)
		m.heat = min(1, m.heat+dt/minigunHeat)
	} else {
		m.speed = max(0, m.speed-dt/minigunCoast)
		m.heat = max(0, m.heat-dt/minigunCool)
	}
	m.phase = float32(math.Mod(float64(m.phase+m.speed*minigunTurn*dt), 1))
}

func (m *minigun) glow() float32 {
	const visible = 0.2
	k := max(0, (m.heat-visible)/(1-visible))
	return k * k * (3 - 2*k)
}

func (g *game) animateMinigun(m *minigun, pos, gun sim.Vec2, reach float32, firing bool, dt float32) {
	m.step(firing, dt)
	apart := float32(smokeApart)
	if firing {
		apart *= 2
	}
	if m.heat < smokeAbove || firing && m.heat < 1 {
		m.smoke = 0
		return
	}
	for m.smoke += dt; m.smoke > apart; m.smoke -= apart {
		from := pos.Add(gun.Mul(reach + rnd(3))).Add(rndVec(1.5))
		if !g.modern() {
			g.effects.smoke(from, smokeSpeed.Mul(0.5), 0.3+rnd(0.4))
			continue
		}
		g.effects.add(particle{
			pos: from, vel: smokeSpeed.Mul(0.6).Add(rndVec(6)), dir: rndVec(1), sprite: "particle_smoke",
			life: 0.7 + rnd(0.7), size: 20 + rnd(6), grow: 30 + rnd(16), spin: rnd(1) - 0.5, layer: layerAir,
		})
	}
}

func (c *canvas) barrelHeat(name string, m *minigun, pos, dir sim.Vec2) {
	if k := m.glow(); k > 0 {
		c.sprite(name, minigunFrames, tint{barrelHeat.r * k, barrelHeat.g * k * k, barrelHeat.b * k * k, barrelHeat.a * k}, pos, dir)
	}
}

func (g *game) drawMinigun(c *canvas, s sim.BodyState, dir sim.Vec2) bool {
	const name, barrels = "weap_mg2", "minigun_spin"
	look := c.sprites.get(name)
	v := g.tanks[s.ID]
	if v == nil || look.barrels == 0 || !g.has(barrels) {
		return false
	}
	c.sprite(name, 0, shadowTint, s.Pos.Add(sim.Vec2{X: 2, Y: 2}), dir)
	at := s.Pos
	if s.Flags&sim.FlagFiring != 0 && math.Mod(g.clock, 0.04) < 0.02 {
		at = at.Sub(dir.Mul(minigunShake))
	}
	c.sprite(barrels, int(v.minigun.phase*minigunFrames), opaque, at, dir)
	c.barrelHeat(barrels, &v.minigun, at, dir)
	if body := look.part(sim.Vec2{}, sim.Vec2{X: look.barrels, Y: look.height}); body != nil {
		c.sized(body, 0, opaque, s.Pos, dir, body.width, body.height)
	}
	return true
}
