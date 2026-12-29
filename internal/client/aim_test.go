package client

import (
	"testing"
	"time"

	"tzod/internal/mapfile"
	"tzod/internal/protocol"
	"tzod/internal/server"
	"tzod/internal/sim"
)

func TestAimShowsSpread(t *testing.T) {
	var a aim
	run := func(own sim.BodyState, seconds float32) float32 {
		for range int(seconds * sim.TickRate) {
			a.step(own, 400)
		}
		return a.radius
	}
	gun := sim.BodyState{Weapon: sim.KindMinigun}
	if radius := run(gun, 1); radius > 6.1 {
		t.Errorf("cold gun: radius %.1f", radius)
	}
	gun.Charge, gun.Flags = 1, sim.FlagFiring
	hot := run(gun, 1)
	if hot < 31 || hot > 35 {
		t.Errorf("hot gun: radius %.1f", hot)
	}
	gun.Flags = 0 // the charge stays the same until the next shot
	if radius := run(gun, 1.5); radius < 15 || radius > 24 {
		t.Errorf("cooling gun: radius %.1f of %.1f", radius, hot)
	}
	if radius := run(gun, 3); radius > 6.1 {
		t.Errorf("gun has cooled: radius %.1f", radius)
	}
	if radius := run(sim.BodyState{Weapon: sim.KindRockets, Charge: 1}, 1); radius < 25 {
		t.Errorf("rockets: radius %.1f", radius)
	}
	if radius := run(sim.BodyState{Weapon: sim.KindGauss, Charge: 1}, 1); radius > 6.1 {
		t.Errorf("gauss: radius %.1f", radius)
	}
}

// giveMinigun is a script that arms the first player.
type giveMinigun struct{ w *sim.World }

func (s giveMinigun) Step() {
	tank := s.w.Players()[0].Tank()
	if tank == nil || tank.State().Weapon != 0 {
		return
	}
	if gun, err := s.w.Create("weap_minigun", tank.Pos); err == nil {
		s.w.Equip(tank, gun.(*sim.Pickup))
	}
}
func (giveMinigun) TakeMessages() []string { return nil }
func (giveMinigun) Close()                 {}

// TestAimGrowsInMatch shoots a minigun on a real server.
func TestAimGrowsInMatch(t *testing.T) {
	t.Parallel()
	cfg := server.Config{Seed: 4, StartScripts: func(w *sim.World, _ *mapfile.Map) (server.Scripts, error) {
		return giveMinigun{w}, nil
	}}
	var a aim
	var cold, hot, cooled float32
	armed := 0
	playSession(t, cfg, 60*time.Millisecond, 9*time.Second, func(g *game, c *sim.Control) {
		if !g.alive || g.own.Weapon != sim.KindMinigun {
			return
		}
		a.step(g.ownNow(), 400)
		armed++
		switch {
		case armed == 30:
			cold = a.radius
		case armed == 150:
			hot = a.radius
		case armed == 360:
			cooled = a.radius
		}
		c.Attack = armed > 30 && armed < 150
	})
	t.Logf("cold %.1f, hot %.1f, cooled %.1f", cold, hot, cooled)
	if cold > 6.1 || hot < 31 || armed < 360 || cooled > 6.1 {
		t.Errorf("cold %.1f, hot %.1f, cooled %.1f after %d ticks", cold, hot, cooled, armed)
	}
}

// TestAimShrinksAfterDeath destroys a tank with a hot minigun.
func TestAimShrinksAfterDeath(t *testing.T) {
	hot := sim.BodyState{Weapon: sim.KindMinigun, Charge: 1, Flags: sim.FlagFiring}
	a := &app{assets: silent(), game: &game{welcome: &protocol.Welcome{}}}
	for range sim.TickRate {
		a.aim.step(hot, 400)
	}
	if a.aim.radius < 30 {
		t.Fatalf("hot gun: radius %.1f", a.aim.radius)
	}
	for range sim.TickRate / 2 {
		a.controls()
	}
	if a.aim.radius > smallest+0.1 || a.aim.heat != 0 {
		t.Errorf("after death: radius %.1f, heat %.1f", a.aim.radius, a.aim.heat)
	}
}
