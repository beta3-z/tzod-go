package client

import (
	"math"

	"tzod/internal/sim"
)

const (
	diskRest     = 5
	diskFast     = 30
	diskFastTime = 0.9
	diskGrip     = 6
	diskSeat     = 8
	diskRise     = 0.16
	diskSeated   = 0.44

	nozzleWarm  = 0.9
	nozzleCool  = 2.2
	nozzleShake = 0.5
	pilotSize   = 5.5
	usualNozzle = 18

	ramOut     = 0.12
	ramBack    = 0.35
	ramReach   = 4
	ramShake   = 0.6
	ramCool    = 1.6
	ramExhaust = 20
	podExhaust = 17
	podSide    = 16.3
)

var nozzleHeat = tint{1, 0.42, 0.1, 0}

type motion struct {
	angle, speed float32
	heat, push   float32
	smoke        float32
}

func toward(x, want, step float32) float32 {
	if x < want {
		return min(want, x+step)
	}
	return max(want, x-step)
}

func (m *motion) spinDisk(age float64, dt float32) {
	want := float32(diskRest)
	if age >= 0 && age < diskFastTime {
		want = diskFast
	}
	m.speed += (want - m.speed) * min(1, diskGrip*dt)
	m.angle = float32(math.Mod(float64(m.angle+m.speed*dt), 2*math.Pi))
}

func (m *motion) burn(firing bool, warm, cool, dt float32) {
	if firing {
		m.heat = min(1, m.heat+dt/warm)
	} else {
		m.heat = max(0, m.heat-dt/cool)
	}
}

func (m *motion) ram(firing bool, dt float32) {
	m.burn(firing, ramOut, ramCool, dt)
	if firing {
		m.push = toward(m.push, 1, dt/ramOut)
	} else {
		m.push = toward(m.push, 0, dt/ramBack)
	}
}

func diskIn(age float64) float32 {
	k := float32(max(0, min(1, (age-diskRise)/(diskSeated-diskRise))))
	return k * k * (3 - 2*k)
}

func (v *tankView) shotAge(gun sim.Kind, now float64) float64 {
	if v == nil || v.shotBy != gun {
		return now - neverShot
	}
	return now - v.shotAt
}

func (g *game) moveGun(v *tankView, s sim.BodyState, firing bool, dt float32) {
	switch s.Weapon {
	case sim.KindRipper:
		v.motion.spinDisk(v.shotAge(sim.KindRipper, g.clock), dt)
	case sim.KindZippo:
		v.motion.burn(firing, nozzleWarm, nozzleCool, dt)
		g.smokeNozzle(v, s, firing, dt)
	case sim.KindRam:
		v.motion.ram(firing, dt)
	default:
		v.motion = motion{}
	}
}

func (g *game) smokeNozzle(v *tankView, s sim.BodyState, firing bool, dt float32) {
	if firing || v.motion.heat < smokeAbove {
		v.motion.smoke = 0
		return
	}
	const puff = 0.1
	gun := s.Dir.Rotate(sim.Direction(s.Aim))
	for v.motion.smoke += dt; v.motion.smoke > puff; v.motion.smoke -= puff {
		g.effects.smoke(s.Pos.Add(gun.Mul(usualNozzle)).Add(rndVec(1.5)), smokeSpeed.Mul(0.5), 0.3+rnd(0.4))
	}
}

func (g *game) shakeOf(s sim.BodyState, reach float32) sim.Vec2 {
	if s.Flags&sim.FlagFiring == 0 {
		return sim.Vec2{}
	}
	return sim.Vec2{X: float32(math.Sin(g.clock * 173)), Y: float32(math.Cos(g.clock * 139))}.Mul(reach)
}

func (g *game) drawRipper(c *canvas, s sim.BodyState, dir sim.Vec2, r recoil) {
	pos, angle, in := g.drawRecoiling(c, s, dir, r), float32(math.Mod(g.clock*diskRest, 2*math.Pi)), float32(1)
	if v := g.tanks[s.ID]; v != nil {
		angle, in = v.motion.angle, diskIn(v.shotAge(sim.KindRipper, g.clock))
	}
	if in > 0 {
		disk := c.sprites.get("projectile_disk")
		size := 0.55 + 0.45*in
		c.sized(disk, 0, fade(min(1, 2*in)), pos.Sub(dir.Mul(diskSeat)), sim.Direction(angle), disk.width*size, disk.height*size)
	}
}

func (g *game) drawZippo(c *canvas, s sim.BodyState, dir sim.Vec2) {
	const name = "weap_zippo"
	pos := s.Pos.Add(g.shakeOf(s, nozzleShake))
	c.sprite(name, 0, shadowTint, pos.Add(sim.Vec2{X: 2, Y: 2}), dir)
	c.sprite(name, 0, opaque, pos, dir)
	nozzle := c.sprites.get(name).nozzle
	if v := g.tanks[s.ID]; v != nil {
		c.ember(pos.Add(dir.Mul(nozzle-2)), v.motion.heat, 20)
	}
	if s.Flags&sim.FlagFiring == 0 {
		flame := c.sprites.get("projectile_fire")
		size := pilotSize * (1 + 0.16*float32(math.Sin(g.clock*31+float64(s.ID))) + 0.1*float32(math.Sin(g.clock*47)))
		c.sized(flame, int(g.clock*14)%len(flame.frames), opaque, pos.Add(dir.Mul(nozzle+1.5)), dir, size*1.3, size)
	}
}

func (g *game) drawRam(c *canvas, s sim.BodyState, dir sim.Vec2) {
	look, pos := c.sprites.get("weap_ram"), s.Pos.Add(g.shakeOf(s, ramShake))
	var now motion
	if v := g.tanks[s.ID]; v != nil {
		now = v.motion
	}
	in := min(ramReach, look.barrels) * (1 - now.push*now.push*(3-2*now.push))
	drawRecoiled(c, look, shadowTint, pos.Add(sim.Vec2{X: 2, Y: 2}), dir, false, [2]float32{float32(int(in)), 0}, 0)
	drawRecoiled(c, look, opaque, pos, dir, false, [2]float32{in, 0}, barrelLap)
	c.ember(pos.Sub(dir.Mul(ramExhaust)), now.heat, 20)
	for _, side := range [2]float32{-podSide, podSide} {
		c.ember(pos.Sub(dir.Mul(podExhaust)).Add(dir.Perp().Mul(side)), now.heat, 13)
	}
}

func (c *canvas) ember(pos sim.Vec2, heat, size float32) {
	k := heat * heat
	if glow := c.sprites["glow"]; glow != nil && k > 0 {
		c.sized(glow, 0, tint{nozzleHeat.r * k, nozzleHeat.g * k * heat, nozzleHeat.b * k * heat, 0}, pos, toRight, size, size)
	}
}
