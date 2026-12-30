package client

import (
	"math"
	"sync/atomic"
	"testing"
	"time"

	"tzod/internal/mapfile"
	"tzod/internal/protocol"
	"tzod/internal/server"
	"tzod/internal/sim"
)

type giveAutocannon struct{ w *sim.World }

func (s giveAutocannon) Step() {
	tank := s.w.Players()[0].Tank()
	if tank == nil || tank.State().Weapon != 0 {
		return
	}
	if gun, err := s.w.Create("weap_autocannon", tank.Pos); err == nil {
		s.w.Equip(tank, gun.(*sim.Pickup))
	}
}
func (giveAutocannon) TakeMessages() []string { return nil }
func (giveAutocannon) Close()                 {}

// TestOwnShotsArePredicted drives and shoots an autocannon on a real server.
// The own shots must start in front of the tank even when the network delays
// every message.
func TestOwnShotsArePredicted(t *testing.T) {
	for _, lag := range []time.Duration{0, 150 * time.Millisecond} {
		t.Run(lag.String(), func(t *testing.T) {
			t.Parallel()
			cfg := server.Config{Seed: 4, StartScripts: func(w *sim.World, _ *mapfile.Map) (server.Scripts, error) {
				return giveAutocannon{w}, nil
			}}
			seen := map[uint32]bool{}
			worst := float32(1e9)
			shots := 0
			playSession(t, cfg, lag, 4*time.Second, func(g *game, c *sim.Control) {
				if !g.alive || g.own.Weapon != sim.KindAutoCannon {
					return
				}
				c.Gas, c.Attack = 1, true
				if g.own.Velocity.Len() < 150 {
					return
				}
				own := g.own.Pos.Add(g.slip)
				for id, v := range g.pred {
					if seen[id] {
						continue
					}
					seen[id] = true
					lead := v.pos.Sub(own).Dot(g.own.Dir)
					worst = min(worst, lead)
					shots++
				}
			})
			if shots == 0 {
				t.Fatal("no own shots were predicted")
			}
			if worst <= 0 {
				t.Errorf("an own shot started %.1f pixels behind the centre of the tank", -worst)
			}
		})
	}
}

type giveRockets struct {
	w     *sim.World
	shots *atomic.Uint32
}

func (s giveRockets) Step() {
	tank := s.w.Players()[0].Tank()
	if tank == nil {
		return
	}
	tank.Health, tank.HealthMax = 1e6, 1e6
	if tank.State().Weapon == 0 {
		if gun, err := s.w.Create("weap_rockets", tank.Pos); err == nil {
			s.w.Equip(tank, gun.(*sim.Pickup))
		}
	}
	s.shots.Store(tank.State().ShotSerial)
}
func (giveRockets) TakeMessages() []string { return nil }
func (giveRockets) Close()                 {}

// TestRocketPredictionStable checks that a rocket keeps its predicted identity
// when snapshots confirm it. Its sound and trail must not start again.
func TestRocketPredictionStable(t *testing.T) {
	for _, lag := range []time.Duration{0, 150 * time.Millisecond} {
		t.Run(lag.String(), func(t *testing.T) {
			t.Parallel()
			var serverShots atomic.Uint32
			cfg := server.Config{Seed: 4, StartScripts: func(w *sim.World, _ *mapfile.Map) (server.Scripts, error) {
				return giveRockets{w, &serverShots}, nil
			}}
			seen := map[uint32]bool{}
			predicted := 0
			playSession(t, cfg, lag, 5*time.Second, func(g *game, c *sim.Control) {
				if !g.alive || g.own.Weapon != sim.KindRockets {
					return
				}
				c.Attack = true
				for id, v := range g.pred {
					if v.kind == sim.KindRocket && !seen[id] {
						seen[id] = true
						predicted++
					}
				}
			})
			shots := int(serverShots.Load())
			if predicted == 0 {
				t.Fatal("no rockets were predicted")
			}
			if predicted > shots+2 {
				t.Errorf("%d predicted rockets for %d server shots", predicted, shots)
			}
		})
	}
}

// TestOwnShotEventsAfterDeath checks that delayed events of a shot that the
// client has already predicted are not played again when the tank is dead.
func TestOwnShotEventsAfterDeath(t *testing.T) {
	g := &game{me: 3, ownIDs: map[uint32]bool{7: true}, alive: false}
	if !g.ownShotEvent(sim.Event{Type: sim.EventShoot, ID: 7}) {
		t.Error("the shoot event of the own tank is played again after death")
	}
	if !g.ownShotEvent(sim.Event{Type: sim.EventLaunch, Ref: 3}) {
		t.Error("the launch event of the own shot is played again after death")
	}
	if g.ownShotEvent(sim.Event{Type: sim.EventShoot, ID: 8}) {
		t.Error("the shoot event of another tank is hidden")
	}
}

type killShooter struct {
	w     *sim.World
	armed *int
}

func (s killShooter) Step() {
	tank := s.w.Players()[0].Tank()
	if tank == nil {
		return
	}
	if tank.State().Weapon == 0 {
		if gun, err := s.w.Create("weap_plazma", tank.Pos); err == nil {
			s.w.Equip(tank, gun.(*sim.Pickup))
		}
		*s.armed = 0
		return
	}
	if *s.armed++; *s.armed == 92 {
		s.w.Damage(tank, 1e9)
	}
}
func (killShooter) TakeMessages() []string { return nil }
func (killShooter) Close()                 {}

// TestShotsFlyOnAfterDeath kills a shooting tank. Shots that the player has
// already seen must go on from where they are, not start again at the gun.
func TestShotsFlyOnAfterDeath(t *testing.T) {
	t.Parallel()
	armed := 0
	cfg := server.Config{Seed: 4, StartScripts: func(w *sim.World, _ *mapfile.Map) (server.Scripts, error) {
		return killShooter{w, &armed}, nil
	}}
	last := map[uint32]sim.Vec2{}
	wasAlive, dead, flying := false, false, 0
	playSession(t, cfg, 150*time.Millisecond, 6*time.Second, func(g *game, c *sim.Control) {
		c.Attack = true
		dead = dead || wasAlive && !g.alive
		wasAlive = g.alive
		if dead && g.alive {
			return // the next tank
		}
		now := map[uint32]sim.Vec2{}
		g.eachProjectile(func(p protocol.Projectile) {
			now[p.ID] = p.Pos
			if !dead {
				return
			}
			flying++
			if was, ok := last[p.ID]; !ok || p.Pos.Sub(was).Len() > 60 {
				t.Errorf("shot %#x appears at %v after the death, it was at %v", p.ID, p.Pos, was)
			}
		})
		last = now
	})
	if !dead || flying == 0 {
		t.Fatalf("dead %v, flying %d", dead, flying)
	}
}

// TestOwnTrails checks where the trails of own shots begin and end.
func TestOwnTrails(t *testing.T) {
	g := &game{
		assets: silent(), me: 3, latest: 100,
		pred: map[uint32]*shot{}, ended: map[uint32]uint64{},
	}
	drawn := func() int { return len(g.effects.particles) }
	s := sim.ShotState{ID: 1, Kind: sim.KindGaussRay, Pos: sim.Vec2{X: 160}, Velocity: sim.Vec2{X: 10000}}
	g.trailOwn(s)
	if n := drawn(); n != 10 {
		t.Errorf("%d particles from the muzzle, want 10", n)
	}
	s.Pos.X = 5000
	g.trailOwn(s)
	if n := drawn(); n != 10 {
		t.Errorf("a correction has drawn %d particles", n-10)
	}
	delete(g.pred, s.ID)
	g.ended[s.ID] = g.latest
	g.trailOwn(s)
	if n := drawn(); n != 10 {
		t.Errorf("a finished trail is drawn again: %d particles", n-10)
	}
}

func TestSpectatorSeesTurrets(t *testing.T) {
	g := &game{}
	if g.mine(0) || g.ownShotEvent(sim.Event{Type: sim.EventLaunch}) {
		t.Error("a spectator owns the shots of turrets")
	}
}

func TestImpossiblePredictionData(t *testing.T) {
	g := &game{right: 100, bottom: 100}
	nan, inf := float32(math.NaN()), float32(math.Inf(1))
	for _, x := range []float32{nan, inf, -1, 1e30} {
		for name, s := range map[string]*protocol.Snapshot{
			"reload": {Bodies: []sim.BodyState{{Reload: x}}},
			"aux":    {Projectiles: []protocol.Projectile{{Aux: x}}},
		} {
			if g.check(s) == nil {
				t.Errorf("%s %v is accepted", name, x)
			}
		}
	}
	if g.check(&protocol.Snapshot{Tick: 1 << 60}) == nil {
		t.Error("a huge tick is accepted")
	}
	if err := g.check(&protocol.Snapshot{Tick: 1 << 30, Bodies: []sim.BodyState{{Reload: 3.7}}, Projectiles: []protocol.Projectile{{Aux: 60}}}); err != nil {
		t.Error(err)
	}
}
