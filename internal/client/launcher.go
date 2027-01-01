package client

import (
	"tzod/internal/protocol"
	"tzod/internal/sim"
)

const (
	launcherSlots = 6
	slotGap       = 4
	rocketSeat    = -5
	rocketRun     = 20

	refillStart = 0.7
	refillStep  = 0.2
	refillTime  = 0.18
)

func seatOf(slot int) float32 { return (float32(launcherSlots-1)/2 - float32(slot)) * slotGap }

func (v *tankView) rocketIn(slot int, now float64) float32 {
	if v == nil || v.shotBy != sim.KindRockets || v.shotBoosted {
		return 1
	}
	age := now - v.shotAt
	if slot > v.shots && age < refillStart {
		return 1
	}
	return float32(min(1, max(0, (age-refillStart-float64(slot)*refillStep)/refillTime)))
}

func (g *game) drawLauncher(c *canvas, pos, dir sim.Vec2, v *tankView, under float32) {
	c.sprite("launcher", 0, shadowTint, pos.Add(sim.Vec2{X: under, Y: under}), dir)
	c.sprite("launcher", 0, opaque, pos, dir)
	s, seated := c.sprites.get("projectile_rocket"), c.sprites.get("launcher").seated
	for slot := range launcherSlots {
		in := v.rocketIn(slot, g.clock)
		if in == 0 {
			continue
		}
		at := pos.Add(dir.Mul(rocketSeat - 8*(1-in))).Add(dir.Perp().Mul(seatOf(slot)))
		c.sized(s, 0, fade(in), at, dir, s.width*seated, s.height*seated)
	}
}

func leavingLauncher(rocket, tank, dir sim.Vec2, seated float32) (shown sim.Vec2, size float32) {
	const muzzle, free, rack = 15, 75, 15
	rel := rocket.Sub(tank)
	along := rel.Dot(dir)
	side := rel.Sub(dir.Mul(along))
	if along < 0 || along > free || side.Len() > rack {
		return rocket, 1
	}
	held := min(1, (free-along)/(free-muzzle))
	const widen = float32(launcherSlots-1)*slotGap/rack - 1
	return rocket.Sub(dir.Mul((muzzle - rocketSeat) * held)).Add(side.Mul(widen * held)), 1 - (1-seated)*held
}

func (g *game) drawRocket(c *canvas, p protocol.Projectile, dir sim.Vec2) {
	s, pos, size := c.sprites.get("projectile_rocket"), p.Pos, float32(1)
	if g.has("launcher") && p.Owner != 0 {
		for _, b := range g.bodies {
			if b.Kind == sim.KindTank && b.PlayerID == p.Owner && b.Weapon == sim.KindRockets {
				pos, size = leavingLauncher(p.Pos, g.bodyNow(b).Pos, dir, c.sprites.get("launcher").seated)
				break
			}
		}
	}
	c.sized(s, 0, opaque, pos, dir, s.width*size, s.height*size)
}

func (g *game) backBlast(v *tankView, slot int) {
	if !g.has("launcher") {
		return
	}
	gun := v.drawn.Dir.Rotate(sim.Direction(v.drawn.Aim))
	from := v.drawn.Pos.Sub(gun.Mul(15)).Add(gun.Perp().Mul(seatOf(slot)))
	for range 3 {
		g.effects.smoke(from, gun.Mul(-60-rnd(60)).Add(rndVec(14)), 0.2+rnd(0.35))
	}
	g.effects.add(particle{
		pos: from, dir: gun.Neg(), sprite: "particle_fire3", life: 0.1, fade: true, layer: layerAir,
	})
}
