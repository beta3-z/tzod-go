package client

import (
	"crypto/sha256"
	"io/fs"
	"math"
	"math/rand/v2"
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
	predicted := sim.Event{Type: sim.EventShoot, Kind: sim.KindPlasma, ID: tank.ID, Shot: 1}
	missed := predicted
	missed.Shot = 2
	for _, alive := range []bool{true, false} {
		g.alive = alive
		if !g.ownShotEvent(predicted, 104) {
			t.Errorf("alive %v: a predicted shot is heard twice", alive)
		}
		if g.ownShotEvent(missed, 104) {
			t.Errorf("alive %v: a shot without a prediction is not heard", alive)
		}
		if !g.ownShotEvent(sim.Event{Type: sim.EventLaunch, Player: g.me}, 104) {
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
		Events:      []sim.Event{{Type: sim.EventLaunch, Kind: sim.KindPlasmaClod, ID: 9000, Player: g.me, Serial: 1, Pos: muzzle, Dir: velocity}},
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
	if n := len(g.effects.particles); n != 5 {
		t.Errorf("%d particles before the change, want 5", n)
	}
	s.Kind = sim.KindTankBullet
	g.trailOwn(s)
	if n := len(g.effects.particles); n != 5 {
		t.Errorf("the way is drawn again with %d particles", n-5)
	}
	s.Pos.X = 240
	g.trailOwn(s)
	if n := len(g.effects.particles); n != 9 {
		t.Errorf("%d particles after the change, want 4", n-5)
	}
	if got := g.pred[s.ID].kind; got != sim.KindTankBullet {
		t.Errorf("the trail is of kind %d", got)
	}
}

func TestReportedShotsAreForgottenInTime(t *testing.T) {
	g, tank := predictedGame(t)
	const first, step, shots = 102, 20, 700
	shoot := func(serial uint32) (sim.Event, uint64) {
		return sim.Event{Type: sim.EventShoot, Kind: tank.Weapon, ID: tank.ID, Shot: serial}, first + step*uint64(serial-1) + 2
	}
	for serial := range uint32(shots) {
		tank.ShotSerial = serial
		g.receive(&protocol.Snapshot{Tick: first + step*uint64(serial), InputSeq: g.seq, Bodies: []sim.BodyState{tank}})
		g.control(sim.Control{Attack: true})
	}
	for serial := uint32(1); serial <= shots; serial++ {
		if !g.ownShotEvent(shoot(serial)) {
			t.Fatalf("shot %d is forgotten before the server has confirmed it", serial)
		}
	}
	_, middle := shoot(shots / 2)
	g.show(&protocol.Snapshot{Tick: middle})
	if g.ownShotEvent(shoot(shots/2 - 2)) {
		t.Error("an old shot is still remembered")
	}
	if !g.ownShotEvent(shoot(shots / 2)) {
		t.Error("a shot is forgotten too early")
	}
}

func TestShotAfterCancelledOneIsSeen(t *testing.T) {
	g, tank := predictedGame(t)
	tick := uint64(102)
	flashes := func(frames int, attack bool) int {
		n := 0
		for range frames {
			g.receive(&protocol.Snapshot{Tick: tick, InputSeq: g.seq, Bodies: []sim.BodyState{tank}})
			tick += 2
			g.control(sim.Control{Attack: attack})
			g.step()
			n += tankFlashes(g)
		}
		return n
	}
	flashes(20, false)
	for _, what := range []string{"cancelled", "next"} {
		if n := flashes(1, true); n != 1 {
			t.Errorf("the %s shot has %d flashes", what, n)
		}
		if n := flashes(30, false); n != 0 {
			t.Errorf("%d flashes after the %s shot", n, what)
		}
	}
}

type delayed[T any] struct {
	items []T
	due   []int
}

func (d *delayed[T]) put(x T, at int) {
	if n := len(d.due); n > 0 {
		at = max(at, d.due[n-1])
	}
	d.items, d.due = append(d.items, x), append(d.due, at)
}

func (d *delayed[T]) take(now int) (x T, ok bool) {
	if len(d.due) == 0 || d.due[0] > now {
		return x, false
	}
	x = d.items[0]
	d.items, d.due = d.items[1:], d.due[1:]
	return x, true
}

type tickSession struct {
	classes  []string
	down, up func() int
	lost     func() bool
	queue    *server.InputQueue
	attack   func(tick int) bool
	watch    func(g *game)
	drive    bool
	boosted  bool
	control  func(g *game) sim.Control
	server   func(w *sim.World, applied uint32)
}

func (c tickSession) play(t *testing.T, ticks int) (fired, seen int) {
	t.Helper()
	data := must(fs.ReadFile(testData, "maps/dm2.tzod"))
	w := must(sim.NewWorld(must(mapfile.Parse(data)), 4))
	pl := w.AddPlayer("tester", sim.DefaultTankClass, "", 0)
	g, err := newGame(silent(), &protocol.Welcome{PlayerID: pl.ID, TickRate: sim.TickRate, Map: "dm2", MapHash: sha256.Sum256(data)}, 0)
	if err != nil {
		t.Fatal(err)
	}
	var snapshots delayed[*protocol.Snapshot]
	var inputs delayed[protocol.Input]
	var applied protocol.Input
	var events []sim.Event
	var removed []sim.Removed
	for now := range ticks {
		for in, ok := inputs.take(now); ok; in, ok = inputs.take(now) {
			if c.queue == nil {
				applied = in
				break
			}
			c.queue.Add(in)
		}
		if c.queue != nil {
			applied = c.queue.Next()
		}
		w.SetControl(pl, applied.Control)
		w.Step()
		if c.server != nil {
			c.server(w, applied.Seq)
		}
		if tank := pl.Tank(); tank != nil {
			tank.Health, tank.HealthMax = 1e6, 1e6
			if tank.State().Weapon == 0 || len(c.classes) > 1 && now%90 == 60 {
				gun := must(w.Create(c.classes[now/90%len(c.classes)], tank.Pos))
				if err := w.Equip(tank, gun.(*sim.Pickup)); err != nil {
					t.Fatal(err)
				}
			}
		}
		if tank := pl.Tank(); c.boosted && tank != nil {
			if s := tank.State(); s.Weapon != 0 && s.Flags&sim.FlagBooster == 0 {
				if err := w.Equip(tank, must(w.Create("pu_booster", tank.Pos)).(*sim.Pickup)); err != nil {
					t.Fatal(err)
				}
			}
		}
		for _, e := range w.TakeEvents() {
			if e.Type == sim.EventShoot && e.Player == pl.ID {
				fired++
			}
			events = append(events, e)
		}
		removed = append(removed, w.TakeRemoved()...)
		if w.Tick()%2 == 0 {
			s := &protocol.Snapshot{Tick: w.Tick(), InputSeq: applied.Seq, Events: events, Removed: removed}
			for _, b := range w.Movable() {
				s.Bodies = append(s.Bodies, w.State(b))
			}
			for _, p := range w.Projectiles() {
				s.Projectiles = append(s.Projectiles, protocol.Projectile{
					ID: p.ID, Owner: p.OwnerID(), Serial: p.Serial(), Kind: p.Kind, Boosted: p.Boosted,
					Pos: p.Pos, Velocity: p.Dir.Mul(p.Speed), KindState: p.KindState(),
				})
			}
			events, removed = nil, nil
			snapshots.put(s, now+c.down())
		}

		for s, ok := snapshots.take(now); ok; s, ok = snapshots.take(now) {
			g.receive(s)
		}
		control := sim.Control{Attack: c.attack(now)}
		if c.drive {
			control.Gas, control.Steering = 0.6, sim.Direction(float32(now/90)*1.7)
			control.RotateWeapon, control.WeaponAngle = true, float32(now/60)
		}
		if c.control != nil {
			control = c.control(g)
		}
		in := g.control(control)
		if c.lost == nil || !c.lost() {
			inputs.put(in, now+1+c.up())
		}
		g.step()
		seen += tankFlashes(g)
		if c.watch != nil {
			c.watch(g)
		}
	}
	return fired, seen
}

func tankFlashes(g *game) int {
	const radius, life = 200, 0.15
	n := 0
	for _, x := range g.effects.glows {
		if x.radius == radius && x.life == life {
			n++
		}
	}
	g.effects.glows = nil
	return n
}

func constant(n int) func() int { return func() int { return n } }

func jitter(seed uint64, least, most int) func() int {
	rnd := rand.New(rand.NewPCG(seed, 1))
	return func() int { return least + rnd.IntN(most-least+1) }
}

func shootInBursts(tick int) bool { return tick > 200 && tick < 900 && tick/40%4 != 3 }

func TestEveryShotIsSeenOnce(t *testing.T) {
	for _, class := range []string{"weap_minigun", "weap_autocannon", "weap_plazma", "weap_cannon"} {
		for seed := range uint64(10) {
			for name, c := range map[string]tickSession{
				"no lag":         {down: constant(0), up: constant(0)},
				"lag":            {down: constant(5), up: constant(4)},
				"late snapshots": {down: jitter(seed, 0, 12), up: constant(4)},
				"late inputs":    {down: constant(4), up: jitter(seed, 0, 12)},
				"both late":      {down: jitter(seed+100, 0, 12), up: jitter(seed, 0, 12)},
			} {
				c.classes, c.attack = []string{class}, shootInBursts
				if fired, seen := c.play(t, 1000); seen != fired || fired < 5 {
					t.Errorf("%s, %s, seed %d: %d shots are seen, the server has fired %d", class, name, seed, seen, fired)
				}
			}
		}
	}
}

func TestNewWeaponHidesNoShots(t *testing.T) {
	const changes, unawareTicks, fastestReload = 8, 12, 2
	for _, classes := range [][]string{{"weap_cannon", "weap_plazma"}, {"weap_minigun", "weap_autocannon"}} {
		c := tickSession{classes: classes, down: constant(5), up: constant(4), attack: shootInBursts}
		fired, seen := c.play(t, 1000)
		if fired < 5 || seen < fired || seen > fired+changes*unawareTicks/fastestReload {
			t.Errorf("%v: %d shots are seen, the server has fired %d", classes, seen, fired)
		}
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
	if g.mine(0) || g.ownShotEvent(sim.Event{Type: sim.EventLaunch}, 1) {
		t.Error("a spectator owns the shots of turrets")
	}
}

func TestImpossiblePredictionData(t *testing.T) {
	g := &game{right: 100, bottom: 100}
	nan, inf := float32(math.NaN()), float32(math.Inf(1))
	for _, x := range []float32{nan, inf, -1, 1e30} {
		for name, s := range map[string]*protocol.Snapshot{
			"reload":     {Bodies: []sim.BodyState{{Reload: float64(x)}}},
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

func TestTankFallsWhereItWasSeen(t *testing.T) {
	g, tank := predictedGame(t)
	tick := uint64(102)
	for range 20 {
		g.receive(&protocol.Snapshot{Tick: tick, InputSeq: g.seq, Bodies: []sim.BodyState{tank}})
		tick += 2
		for range 2 {
			g.control(sim.Control{Gas: 1, Steering: sim.Vec2{X: 1}})
			g.step()
		}
	}
	for range 8 {
		g.control(sim.Control{Gas: 1, Steering: sim.Vec2{X: 1}})
		g.step()
	}
	drawn := func() sim.Vec2 { return g.bodyNow(g.bodies[tank.ID]).Pos }
	seen := drawn()
	if seen.Sub(tank.Pos).Len() < 1 {
		t.Fatal("the prediction does not move the tank")
	}
	score := sim.Vec2{X: 700, Y: 700}
	g.effects = effects{}
	g.receive(&protocol.Snapshot{
		Tick: tick, InputSeq: g.seq,
		Removed: []sim.Removed{{ID: tank.ID, Kind: sim.KindTank, Pos: tank.Pos, Destroyed: true}},
		Events: []sim.Event{
			{Type: sim.EventExplosion, Kind: sim.KindExplosionBig, Pos: tank.Pos},
			{Type: sim.EventExplosion, Kind: sim.KindExplosionBig, Pos: score},
		},
	})
	for frame := 0; g.bodies[tank.ID].ID != 0; frame++ {
		if d := drawn().Sub(seen).Len(); d > 0.01 {
			t.Fatalf("the tank jumps by %.1f pixels before it explodes", d)
		}
		if frame > 60 {
			t.Fatal("the tank does not disappear")
		}
		g.control(sim.Control{})
		g.step()
	}
	at := map[sim.Vec2]bool{}
	for _, x := range g.effects.glows {
		at[x.pos] = true
	}
	if !at[seen] || !at[score] || at[tank.Pos] {
		t.Errorf("explosions at %v, want %v and %v", at, seen, score)
	}
}

func TestPingFollowsTheDelay(t *testing.T) {
	for _, delay := range []uint32{0, 9, 30} {
		g, tank := predictedGame(t)
		for frame := range uint32(120) {
			if frame%2 == 0 && frame > delay {
				g.receive(&protocol.Snapshot{Tick: 102 + uint64(frame), InputSeq: g.seq - delay, Bodies: []sim.BodyState{tank}})
			}
			g.control(sim.Control{})
			g.step()
		}
		if got, want := g.ping.milliseconds(), int(delay)*1000/sim.TickRate; !g.ping.known || got != want {
			t.Errorf("a delay of %d ticks is shown as %d ms, want %d", delay, got, want)
		}
	}
}

func TestPingShowsTheLagOfTheNetwork(t *testing.T) {
	const above, below = 60 * time.Millisecond, 2 * time.Second / sim.TickRate
	for _, lag := range []time.Duration{0, 150 * time.Millisecond} {
		t.Run(lag.String(), func(t *testing.T) {
			t.Parallel()
			least, most := time.Hour, time.Duration(0)
			playSession(t, server.Config{Seed: 4}, lag, 3*time.Second, func(g *game, _ *sim.Control) {
				if g.ping.samples == 0 && g.ping.known {
					got := time.Duration(g.ping.milliseconds()) * time.Millisecond
					least, most = min(least, got), max(most, got)
				}
			})
			t.Logf("ping from %v to %v", least, most)
			if most < lag-below || least > lag+above {
				t.Errorf("ping from %v to %v with a lag of %v", least, most, lag)
			}
		})
	}
}

func TestOwnShotsMoveSmoothly(t *testing.T) {
	for _, class := range []string{"weap_zippo", "weap_ripper", "weap_cannon", "weap_rockets", "weap_minigun"} {
		last := map[uint32]sim.Vec2{}
		compared, jumps, worst := 0, 0, float32(0)
		session := tickSession{classes: []string{class}, down: constant(5), up: constant(4), attack: shootInBursts, drive: true, boosted: class == "weap_ripper", watch: func(g *game) {
			now := map[uint32]sim.Vec2{}
			for _, s := range g.predictedShots() {
				now[s.ID] = s.Pos
				if was, ok := last[s.ID]; ok {
					compared++
					extra := s.Pos.Sub(was).Len() - s.Velocity.Len()*sim.Step
					worst = max(worst, extra)
					if extra > 6 {
						jumps++
					}
				}
			}
			last = now
		}}
		session.play(t, 1000)
		t.Logf("%s: %d moves, %d jumps, the worst is %.1f pixels too long", class, compared, jumps, worst)
		if compared < 50 || jumps*50 > compared {
			t.Errorf("%s: %d of %d moves are jumps, the worst is %.1f pixels too long", class, jumps, compared, worst)
		}
	}
}

func TestLargeCorrectionIsNotSmoothed(t *testing.T) {
	for _, c := range []struct {
		offset float32
		smooth bool
	}{{20, true}, {159, true}, {161, false}, {400, false}} {
		g, tank := predictedGame(t)
		plasma := protocol.Projectile{ID: 9000, Owner: g.me, Serial: 1, Kind: sim.KindPlasmaClod, Pos: sim.Vec2{X: 1000, Y: 700}, Velocity: sim.Vec2{X: 800}}
		show := func(tick uint64) sim.Vec2 {
			g.receive(&protocol.Snapshot{Tick: tick, Bodies: []sim.BodyState{tank}, Projectiles: []protocol.Projectile{plasma}})
			return g.shotsNow()[sim.ShotID(1)]
		}
		before := show(102)
		plasma.Pos.Y += c.offset
		want := plasma.Pos
		if c.smooth {
			want = before
		}
		if got := show(104); got.Sub(want).Len() > 0.01 {
			t.Errorf("a correction of %v pixels: the shot is at %v, want %v", c.offset, got, want)
		}
		for range 120 {
			g.slip = sim.Vec2{}
			for id, d := range g.drift {
				g.drift[id] = d.Mul(0.92)
			}
		}
		if got := g.shotsNow()[sim.ShotID(1)]; got.Sub(plasma.Pos).Len() > 0.1 {
			t.Errorf("a correction of %v pixels: the shot stays at %v, the server has it at %v", c.offset, got, plasma.Pos)
		}
	}
}

func TestTankFallsWhereItWasSeenAfterStall(t *testing.T) {
	g, tank := predictedGame(t)
	g.receive(&protocol.Snapshot{Tick: 102, Bodies: []sim.BodyState{tank}})
	for range 30 {
		g.control(sim.Control{Gas: 1, Steering: sim.Vec2{X: 1}})
		g.step()
	}
	seen := g.bodyNow(g.bodies[tank.ID]).Pos
	if seen.Sub(tank.Pos).Len() < 1 {
		t.Fatal("the prediction does not move the tank")
	}
	next := tank
	next.ID, next.Pos = tank.ID+1, sim.Vec2{X: 900, Y: 600}
	hit := tank.Pos
	g.receive(&protocol.Snapshot{
		Tick: 104, InputSeq: g.seq,
		Removed: []sim.Removed{{ID: tank.ID, Kind: sim.KindTank, Pos: tank.Pos, Destroyed: true}},
		Events: []sim.Event{
			{Type: sim.EventExplosion, Kind: sim.KindExplosionBig, Pos: tank.Pos},
			{Type: sim.EventExplosion, Kind: sim.KindExplosionStandard, Pos: hit},
		},
	})
	g.receive(&protocol.Snapshot{Tick: 106, InputSeq: g.seq, Bodies: []sim.BodyState{next}})
	if !g.alive {
		t.Fatal("the next tank is not known")
	}
	if at := g.bodyNow(g.bodies[tank.ID]).Pos; at.Sub(seen).Len() > 0.01 {
		t.Errorf("the old tank is drawn at %v, it was seen at %v", at, seen)
	}
	g.effects = effects{}
	for range 60 {
		g.step()
		if g.bodies[tank.ID].ID == 0 {
			break
		}
	}
	at := map[sim.Vec2]int{}
	for _, x := range g.effects.glows {
		at[x.pos]++
	}
	if at[seen] == 0 || at[hit] == 0 {
		t.Errorf("explosions at %v, want the tank at %v and the rocket at %v", at, seen, hit)
	}
	if len(g.fallen) != 0 {
		t.Error("the fallen tank is still remembered")
	}
}
