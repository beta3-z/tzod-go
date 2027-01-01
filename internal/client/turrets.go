package client

import (
	"math"

	"tzod/internal/sim"
)

const (
	riseFrames  = 24
	gunShadow   = 4
	shadowFrom  = 0.6
	bunkerDusts = 9
	bunkerRim   = 19

	gatlingMuzzle = 26
	gatlingPivot  = -1.5
	gatlingTilt   = 0.56
	gatlingEmber  = 15

	turretRails = 2
	railPause   = 0.6
	railSide    = 7
	railMiddle  = 13
	railEmber   = 20

	loadFrames = 32
	loadStart  = 0.06
	loadEnd    = 0.84

	launcherMouth = 14
	launchSmoke   = 7
)

var turretRecoils = map[sim.Kind]recoil{
	sim.KindTurretCannon:  {sprite: "turret_cannon", depth: 6, jolt: 1, kick: 0.02, hold: 0.03, returned: 0.3},
	sim.KindTurretRocket:  {sprite: "turret_rocket", jolt: 2, kick: 0.03, hold: 0.04, returned: 0.4},
	sim.KindTurretMinigun: {sprite: "turret_mg", jolt: 0.9, kick: 0.01, returned: 0.06},
	sim.KindTurretGauss:   {sprite: "turret_gauss", jolt: 3, kick: 0.02, hold: 0.03, returned: 0.18},
}

type turretView struct {
	shotAt  float64
	rails   [turretRails]float64
	gatling minigun
}

func newTurretView() *turretView {
	return &turretView{shotAt: neverShot, rails: [turretRails]float64{neverShot, neverShot}}
}

func (v *turretView) shoot(now float64) {
	rail := 0
	if now-v.rails[0] < railPause && v.rails[1] < v.rails[0] {
		rail = 1
	}
	v.shotAt, v.rails[rail] = now, now
}

func (g *game) nest(id uint32) *turretView {
	v := g.nests[id]
	if v == nil {
		v = newTurretView()
		g.nests[id] = v
	}
	return v
}

func (g *game) turretNow(id uint32) turretView {
	if v := g.nests[id]; v != nil {
		return *v
	}
	return *newTurretView()
}

func (g *game) animateGatling(s sim.BodyState, dt float32) {
	gun, reach := sim.Direction(s.Aim), float32(gatlingMuzzle-3)
	if s.Charge < 1 {
		reach = max(0, alongRising(s.Charge, gatlingMuzzle))
	}
	g.animateMinigun(&g.nest(s.ID).gatling, s.Pos, gun, reach, s.Flags&sim.FlagFiring != 0, dt)
}

func alongRising(open, far float32) float32 {
	k := max(0, min(1, (open-gatlingTilt)/(1-gatlingTilt)))
	tilt := math.Pi / 2 * float64(1-k*k*(3-2*k))
	return gatlingPivot + (far-gatlingPivot)*float32(math.Cos(tilt))
}

func loading(age float64) (frame int) {
	return int(max(0, min(1, (age-loadStart)/(loadEnd-loadStart))) * (loadFrames - 1))
}

func (g *game) drawTurret(c *canvas, s sim.BodyState) {
	platform, gun := turretSprites(s.Kind)
	open := max(0, min(1, s.Charge))
	last := len(g.assets.sprites.get(platform).frames) - 1
	frame := int(float32(last) * open)
	if g.modern() {
		c.sprite(platform, frame, shadowTint, s.Pos.Add(sim.Vec2{X: gunShadow, Y: gunShadow}), s.Dir)
	}
	c.sprite(platform, frame, opaque, s.Pos, s.Dir)
	v := g.turretNow(s.ID)
	if open < 1 {
		g.drawRising(c, gun+"_rise", s.Pos, s.Dir, open)
		if open > shadowFrom && g.has(gun+"_rise") {
			g.drawEmbers(c, s, v, open)
		}
		return
	}
	dir, r, age := sim.Direction(s.Aim), turretRecoils[s.Kind], g.clock-v.shotAt
	look, kick := c.sprites.get(gun), r.at(age, false)
	pos := s.Pos.Sub(dir.Mul(r.jolt * kick))
	under := pos.Add(sim.Vec2{X: gunShadow, Y: gunShadow})
	if back := min(r.depth, look.barrels) * kick; back > 0 {
		drawRecoiled(c, look, shadowTint, under, dir, false, [2]float32{float32(int(back)), 0}, 0)
		drawRecoiled(c, look, opaque, pos, dir, false, [2]float32{back, 0}, barrelLap)
		return
	}
	switch {
	case s.Kind == sim.KindTurretMinigun && g.has("turret_mg_spin"):
		turned := int(v.gatling.phase * minigunFrames)
		c.sprite("turret_mg_spin", turned, shadowTint, under, dir)
		c.sprite("turret_mg_spin", turned, opaque, pos, dir)
		c.barrelHeat("turret_mg_spin", &v.gatling, pos, dir)
	case s.Kind == sim.KindTurretRocket && g.has("turret_rocket_load"):
		c.sprite("turret_rocket_load", loading(age), shadowTint, under, dir)
		c.sprite("turret_rocket_load", loading(age), opaque, pos, dir)
	default:
		c.sprite(gun, 0, shadowTint, under, dir)
		c.sprite(gun, 0, opaque, pos, dir)
	}
	if s.Kind == sim.KindTurretGauss && g.has("turret_gauss_glow") {
		for rail, at := range v.rails {
			for coil := range gaussCoils {
				if spark, heat := coilGlow(coil, g.clock-at); heat > 0 {
					c.sprite("turret_gauss_glow", rail*gaussCoils+coil, coilTone(spark, heat), pos, dir)
				}
			}
		}
	}
}

func (g *game) drawEmbers(c *canvas, s sim.BodyState, v turretView, open float32) {
	if s.Kind == sim.KindTurretMinigun {
		c.ember(s.Pos.Add(s.Dir.Mul(alongRising(open, gatlingMuzzle))), v.gatling.glow(), gatlingEmber)
		return
	}
	for rail, at := range v.rails {
		_, heat := coilGlow(0, g.clock-at)
		side := float32(rail*2-1) * railSide
		c.ember(s.Pos.Add(s.Dir.Mul(alongRising(open, railMiddle))).Add(s.Dir.Perp().Mul(side)), heat, railEmber)
	}
}

func (g *game) drawRising(c *canvas, name string, pos, dir sim.Vec2, open float32) {
	if !g.has(name) {
		return
	}
	frame := int(open * (riseFrames - 1))
	if up := max(0, (open-shadowFrom)/(1-shadowFrom)); up > 0 {
		c.sprite(name, frame, tint{a: shadowTint.a * up}, pos.Add(sim.Vec2{X: gunShadow, Y: gunShadow}.Mul(up)), dir)
	}
	c.sprite(name, frame, opaque, pos, dir)
}

func (g *game) openBunker(pos sim.Vec2) {
	if !g.has("particle_dust") || !g.effects.near(pos, attention) {
		return
	}
	for i := range bunkerDusts {
		way := sim.Direction((float32(i) + rnd(0.8)) * 2 * math.Pi / bunkerDusts)
		g.effects.add(particle{
			pos: pos.Add(way.Mul(bunkerRim)), vel: way.Mul(14 + rnd(16)), dir: rndVec(1), sprite: "particle_dust",
			life: 0.4 + rnd(0.5), size: 10, grow: 14 + rnd(8), slowing: true, layer: layerAir,
		})
	}
}
