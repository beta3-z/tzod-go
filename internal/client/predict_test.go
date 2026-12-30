package client

import (
	"crypto/sha256"
	"io/fs"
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

func predictedGame(t *testing.T) (*game, sim.BodyState) {
	t.Helper()
	a := silent()
	data := must(fs.ReadFile(testData, "maps/dm1.tzod"))
	tank := sim.BodyState{
		ID: 7000, Kind: sim.KindTank, PlayerID: 3, Pos: sim.Vec2{X: 200, Y: 200}, Dir: sim.Vec2{X: 1},
		Health: 1, HealthMax: 1, Weapon: sim.KindPlasma,
	}
	g, err := newGame(a, &protocol.Welcome{PlayerID: 3, TickRate: sim.TickRate, Tick: 100, Map: "dm1", MapHash: sha256.Sum256(data)}, 0)
	if err != nil {
		t.Fatal(err)
	}
	return g, tank
}

func TestOnlyReportedShotsAreHidden(t *testing.T) {
	g, tank := predictedGame(t)
	g.receive(&protocol.Snapshot{Tick: 102, Bodies: []sim.BodyState{tank}})
	g.control(sim.Control{Attack: true})
	predicted := sim.Event{Type: sim.EventShoot, Kind: sim.KindPlasma, ID: tank.ID, Ref: 1}
	missed := predicted
	missed.Ref = 2
	for _, alive := range []bool{true, false} {
		g.alive = alive
		if !g.ownShotEvent(predicted) {
			t.Errorf("alive %v: a predicted shot is heard twice", alive)
		}
		if g.ownShotEvent(missed) {
			t.Errorf("alive %v: a shot without a prediction is not heard", alive)
		}
		if !g.ownShotEvent(sim.Event{Type: sim.EventLaunch, Ref: g.me}) {
			t.Errorf("alive %v: the server copy of an own projectile is shown", alive)
		}
	}
}

func TestUnpredictedTrailStartsAtTheMuzzle(t *testing.T) {
	g, tank := predictedGame(t)
	muzzle, now := sim.Vec2{X: 215, Y: 200}, sim.Vec2{X: 265, Y: 200}
	velocity := sim.Vec2{X: 800}
	g.receive(&protocol.Snapshot{
		Tick: 102, Bodies: []sim.BodyState{tank},
		Events:      []sim.Event{{Type: sim.EventLaunch, Kind: sim.KindPlasmaClod, ID: 9000, Ref: g.me, Serial: 1, Pos: muzzle, Dir: velocity}},
		Projectiles: []protocol.Projectile{{ID: 9000, Owner: g.me, Serial: 1, Kind: sim.KindPlasmaClod, Pos: now, Velocity: velocity}},
	})
	g.animatePredictedShots()
	if n := len(g.effects.particles); n < 12 || n > 14 {
		t.Errorf("%d particles for a trail of 50 pixels, want 13", n)
	}
}

func TestServerHitFinishesTheTrail(t *testing.T) {
	at := func(x float32) sim.Vec2 { return sim.Vec2{X: x, Y: 200} }
	id := sim.ShotID(1)
	for _, c := range []struct {
		name  string
		drawn *trailEnd
		hit   sim.Vec2
		want  int
	}{
		{"not predicted", nil, at(300), 20},
		{"predicted too short", &trailEnd{pos: at(260), dir: sim.Vec2{X: 1}}, at(300), 10},
		{"predicted too long", &trailEnd{pos: at(400), dir: sim.Vec2{X: 1}}, at(300), 0},
		{"predicted elsewhere", &trailEnd{pos: at(260), dir: sim.Vec2{X: 1}}, sim.Vec2{X: 300, Y: 260}, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			g, _ := predictedGame(t)
			g.fired[9000] = ownShot{id: id, last: at(220)}
			if c.drawn != nil {
				g.ended[id] = *c.drawn
			}
			g.finishOwnTrail(sim.Event{Type: sim.EventHit, Kind: sim.KindPlasmaClod, ID: 9000, Pos: c.hit})
			if n := len(g.effects.particles); n != c.want {
				t.Errorf("%d particles, want %d", n, c.want)
			}
		})
	}
}

func TestShardsDrawNoFalseLines(t *testing.T) {
	const shard = 1<<30 | 7<<8 | 3
	predicted := trailEnd{pos: sim.Vec2{X: 340, Y: 200}, dir: sim.Vec2{X: 1}}
	for _, c := range []struct {
		name string
		hit  sim.Vec2
		want int
	}{
		{"the same way", sim.Vec2{X: 380, Y: 200}, 8},
		{"another random way", sim.Vec2{X: 340, Y: 280}, 0},
		{"a little aside", sim.Vec2{X: 380, Y: 220}, 0},
		{"back", sim.Vec2{X: 300, Y: 200}, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			g, _ := predictedGame(t)
			g.fired[9000] = ownShot{id: sim.ShotID(shard), last: sim.Vec2{X: 300, Y: 200}}
			g.ended[sim.ShotID(shard)] = predicted
			g.finishOwnTrail(sim.Event{Type: sim.EventHit, Kind: sim.KindBullet, ID: 9000, Pos: c.hit})
			if n := len(g.effects.particles); n != c.want {
				t.Errorf("%d particles, want %d", n, c.want)
			}
		})
	}
}

func TestDiskTrailAfterBounces(t *testing.T) {
	bounce, last := sim.Vec2{X: 300, Y: 200}, sim.Vec2{X: 300, Y: 260}
	hits := []sim.Event{
		{Type: sim.EventHit, Kind: sim.KindDisk, ID: 9000, Pos: bounce, Value: 1},
		{Type: sim.EventHit, Kind: sim.KindDisk, ID: 9000, Pos: last},
	}
	for name, want := range map[string]int{"not predicted": 28, "broken prediction": 0} {
		t.Run(name, func(t *testing.T) {
			g, _ := predictedGame(t)
			g.fired[9000] = ownShot{id: sim.ShotID(1), last: sim.Vec2{X: 220, Y: 200}}
			if want == 0 {
				g.ended[sim.ShotID(1)] = trailEnd{pos: sim.Vec2{X: 260, Y: 200}, dir: sim.Vec2{X: 1}}
			}
			for _, e := range hits {
				g.finishOwnTrail(e)
			}
			if n := len(g.effects.particles); n != want {
				t.Errorf("%d particles, want %d", n, want)
			}
		})
	}
}

func TestTrailTakesTheKindOfTheServer(t *testing.T) {
	g, _ := predictedGame(t)
	s := sim.ShotState{ID: sim.ShotID(1), Kind: sim.KindPlasmaClod, Pos: sim.Vec2{X: 220, Y: 200}, Start: sim.Vec2{X: 200, Y: 200}, Velocity: sim.Vec2{X: 800}}
	g.trailOwn(s)
	s.Kind = sim.KindTankBullet
	g.trailOwn(s)
	if got := g.pred[s.ID].kind; got != sim.KindTankBullet {
		t.Errorf("the trail is of kind %d", got)
	}
}

type changeWeapons struct {
	w     *sim.World
	ticks *int
	shots *atomic.Uint32
}

func (s changeWeapons) Step() {
	tank := s.w.Players()[0].Tank()
	if tank == nil {
		return
	}
	tank.Health, tank.HealthMax = 1e6, 1e6
	*s.ticks++
	if *s.ticks%90 == 60 {
		class := []string{"weap_cannon", "weap_plazma"}[*s.ticks/90%2]
		if gun, err := s.w.Create(class, tank.Pos); err == nil {
			s.w.Equip(tank, gun.(*sim.Pickup))
		}
	}
	s.shots.Store(tank.State().ShotSerial)
}
func (changeWeapons) TakeMessages() []string { return nil }
func (changeWeapons) Close()                 {}

func TestEveryShotIsHeardOnce(t *testing.T) {
	for _, lag := range []time.Duration{0, 150 * time.Millisecond} {
		t.Run(lag.String(), func(t *testing.T) {
			t.Parallel()
			ticks := 0
			var shots atomic.Uint32
			cfg := server.Config{Seed: 4, StartScripts: func(w *sim.World, _ *mapfile.Map) (server.Scripts, error) {
				return changeWeapons{w, &ticks, &shots}, nil
			}}
			const length, quiet = 10 * time.Second, 2 * time.Second
			begin := time.Now()
			heard, last := 0, math.Inf(-1)
			playSession(t, cfg, lag, length, func(g *game, c *sim.Control) {
				c.Attack = time.Since(begin) < length-quiet
				if v := g.tanks[g.own.ID]; v != nil && v.shotAt != last {
					heard++
					last = v.shotAt
				}
			})
			if want := int(shots.Load()); heard != want || want < 10 {
				t.Errorf("%d shots are heard, the server has fired %d", heard, want)
			}
		})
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
			return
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

func TestOwnTrails(t *testing.T) {
	g := &game{
		assets: silent(), me: 3, latest: 100,
		pred: map[uint32]*shot{}, ended: map[uint32]trailEnd{},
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
	g.ended[s.ID] = trailEnd{pos: s.Pos, tick: g.latest}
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
			"reload":     {Bodies: []sim.BodyState{{Reload: x}}},
			"kind state": {Projectiles: []protocol.Projectile{{KindState: x}}},
		} {
			if g.check(s) == nil {
				t.Errorf("%s %v is accepted", name, x)
			}
		}
	}
	if g.check(&protocol.Snapshot{Tick: 1 << 60}) == nil {
		t.Error("a huge tick is accepted")
	}
	if err := g.check(&protocol.Snapshot{Tick: 1 << 30, Bodies: []sim.BodyState{{Reload: 3.7}}, Projectiles: []protocol.Projectile{{KindState: 60}}}); err != nil {
		t.Error(err)
	}
}
