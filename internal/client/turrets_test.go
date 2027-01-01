package client

import (
	"testing"

	"github.com/hajimehoshi/ebiten/v2"

	"tzod/internal/sim"
)

var turretKinds = []sim.Kind{sim.KindTurretCannon, sim.KindTurretRocket, sim.KindTurretMinigun, sim.KindTurretGauss}

func turretStrokes(g *game, s sim.BodyState) (list []stroke) {
	c := &canvas{dst: ebiten.NewImage(8, 8), sprites: g.assets.sprites, watch: func(s stroke) { list = append(list, s) }}
	g.drawTurret(c, s)
	return list
}

func TestTurretsKickAndCalmDown(t *testing.T) {
	g, _ := predictedGame(t)
	g.assets.sprites = must(loadTheme(testData, must(loadSprites(testData)), usualTheme))
	for i, kind := range turretKinds {
		s := sim.BodyState{ID: uint32(50 + i), Kind: kind, Pos: sim.Vec2{X: 100, Y: 100}, Dir: toRight, Charge: 1}
		gun := func() stroke { list := turretStrokes(g, s); return list[len(list)-1] }
		rest := gun()
		g.shoot(sim.Event{Type: sim.EventShoot, Kind: kind, ID: s.ID, Pos: s.Pos, Dir: toRight})
		g.clock += turretRecoils[kind].kick
		if kicked := gun(); kicked.pos.X >= rest.pos.X {
			t.Errorf("%s does not kick: %v, at rest %v", turretRecoils[kind].sprite, kicked.pos, rest.pos)
		}
		g.clock += 3
		if after := gun(); after != rest {
			t.Errorf("%s does not come back: %+v, want %+v", turretRecoils[kind].sprite, after, rest)
		}
		if g.removeBody(s.ID); len(g.nests) != 0 {
			t.Errorf("%s: the shot of a destroyed turret is kept", turretRecoils[kind].sprite)
		}
	}
}

func TestGunsComeOutOfBunkers(t *testing.T) {
	g, _ := predictedGame(t)
	classic := must(loadSprites(testData))
	s := sim.BodyState{ID: 50, Pos: sim.Vec2{X: 100, Y: 100}, Dir: toRight}
	for _, kind := range []sim.Kind{sim.KindTurretMinigun, sim.KindTurretGauss} {
		s.Kind = kind
		g.assets.sprites = must(loadTheme(testData, classic, usualTheme))
		for _, x := range []struct {
			open float32
			want int
		}{{0, 3}, {0.3, 3}, {0.9, 4}, {1, 4}} {
			s.Charge = x.open
			if got := len(turretStrokes(g, s)); got != x.want {
				t.Errorf("turret %d open by %v: %d parts, want %d", kind, x.open, got, x.want)
			}
		}
		g.assets.sprites, s.Charge = classic, 0.5
		if got := len(turretStrokes(g, s)); got != 1 {
			t.Errorf("turret %d of Classic: %d parts, its pictures have the gun already", kind, got)
		}
	}
}

func TestGatlingSpinsGlowsAndSmokes(t *testing.T) {
	g, _ := predictedGame(t)
	g.assets.sprites = must(loadTheme(testData, must(loadSprites(testData)), usualTheme))
	s := sim.BodyState{ID: 50, Kind: sim.KindTurretMinigun, Pos: sim.Vec2{X: 100, Y: 100}, Dir: toRight, Charge: 1}
	run := func(firing bool, seconds float64) {
		s.Flags = 0
		if firing {
			s.Flags = sim.FlagFiring
		}
		for at := 0.0; at < seconds; at += sim.Step {
			g.animateGatling(s, sim.Step)
		}
	}
	cold := len(turretStrokes(g, s))
	run(true, 1)
	if len(g.effects.particles) != 0 {
		t.Error("the turret smokes before it is hot")
	}
	run(true, 1.5)
	if v := g.turretNow(s.ID).gatling; v.speed != 1 || v.glow() != 1 {
		t.Errorf("after a long fire: speed %v, glow %v", v.speed, v.glow())
	}
	if hot := len(turretStrokes(g, s)); hot != cold+1 {
		t.Errorf("%d parts of a hot turret, %d of a cold one", hot, cold)
	}
	if len(g.effects.particles) == 0 {
		t.Error("the hot turret does not smoke")
	}
	g.effects.particles = nil
	run(false, 0.5)
	smoke := len(g.effects.particles)
	for _, p := range g.effects.particles {
		if p.pos.X < s.Pos.X+20 {
			t.Errorf("smoke at %v, not at the muzzle", p.pos)
		}
	}
	run(false, 5)
	if v := g.turretNow(s.ID).gatling; smoke == 0 || v.glow() != 0 || v.speed != 0 {
		t.Errorf("%d puffs, then speed %v, glow %v", smoke, v.speed, v.glow())
	}
}

func TestLauncherIsReadyBeforeTheNextShot(t *testing.T) {
	const delay = 0.9
	last := loadFrames - 1
	if loading(0) != 0 || loading(delay) != last || loading(-neverShot) != last {
		t.Errorf("the launcher: picture %d at the shot, %d at the next one, %d at rest", loading(0), loading(delay), loading(-neverShot))
	}
}

func TestMuzzleFollowsTheRisingGun(t *testing.T) {
	last := alongRising(0, gatlingMuzzle)
	for open := float32(0); open <= 1; open += 0.05 {
		now := alongRising(open, gatlingMuzzle)
		if now < last-0.001 {
			t.Errorf("open by %v: the muzzle goes back from %v to %v", open, last, now)
		}
		last = now
	}
	if end := alongRising(1, gatlingMuzzle); abs(end-gatlingMuzzle) > 0.01 {
		t.Errorf("the muzzle of an open turret is at %v", end)
	}
}

func TestRailOfGaussIsColdBeforeItsNextShot(t *testing.T) {
	const delay = 0.95
	for coil := range gaussCoils {
		if _, heat := coilGlow(coil, delay); heat > 0.05 {
			t.Errorf("coil %d has %.2f of its heat at the next shot", coil, heat)
		}
	}
}

func TestRailsOfGaussShootInTurn(t *testing.T) {
	g, _ := predictedGame(t)
	g.assets.sprites = must(loadTheme(testData, must(loadSprites(testData)), usualTheme))
	s := sim.BodyState{ID: 50, Kind: sim.KindTurretGauss, Pos: sim.Vec2{X: 100, Y: 100}, Dir: toRight, Charge: 1}
	cold := len(turretStrokes(g, s))
	shoot := func() [turretRails]float64 {
		g.shoot(sim.Event{Type: sim.EventShoot, Kind: s.Kind, ID: s.ID, Pos: s.Pos, Dir: toRight})
		return g.turretNow(s.ID).rails
	}
	for range 2 {
		g.clock += 3
		if rails := shoot(); rails[0] != g.clock || rails[1] == g.clock {
			t.Errorf("the first shot at %v: rails %v", g.clock, rails)
		}
		g.clock += 0.2
		if rails := shoot(); rails[1] != g.clock || rails[0] == g.clock {
			t.Errorf("the second shot at %v: rails %v", g.clock, rails)
		}
		g.clock += 0.2
		if hot := len(turretStrokes(g, s)); hot != cold+2*gaussCoils {
			t.Errorf("%d parts after two shots, %d before", hot, cold)
		}
	}
	g.clock += 3
	if calm := len(turretStrokes(g, s)); calm != cold {
		t.Errorf("%d parts long after the shots, %d before", calm, cold)
	}
}
