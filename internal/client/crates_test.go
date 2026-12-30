package client

import (
	"math"
	"testing"

	"tzod/internal/sim"
)

type crateChase struct {
	id                  uint32
	real                map[uint32]sim.Vec2
	off, late, jump     float64
	compared            int
	worstJump           float32
	last                sim.Vec2
	predicted, released int
}

func (c *crateChase) session(t *testing.T, down, up func() int, chaseUntil int) tickSession {
	c.real = map[uint32]sim.Vec2{}
	type drawn struct{ crate, delayed sim.Vec2 }
	waiting := map[uint32]drawn{}
	ticks := 0
	return tickSession{
		classes: []string{"weap_cannon"}, down: down, up: up, attack: func(int) bool { return false },
		server: func(w *sim.World, applied uint32) {
			if tank := w.Players()[0].Tank(); c.id == 0 && tank != nil {
				crate := must(w.Create("crate", tank.Pos.Add(tank.Dir.Mul(90)))).(*sim.Body)
				crate.Health, crate.HealthMax = 1e6, 1e6
				c.id = crate.ID
			}
			if crate := w.Body(c.id); crate != nil {
				c.real[applied] = crate.Pos
			}
			for seq, d := range waiting {
				if at, ok := c.real[seq]; ok {
					c.off += float64(d.crate.Sub(at).Len())
					c.late += float64(d.delayed.Sub(at).Len())
					c.compared++
					delete(waiting, seq)
				}
			}
		},
		control: func(g *game) sim.Control {
			if ticks++; ticks > chaseUntil || g.bodies[c.id].ID == 0 {
				return sim.Control{}
			}
			return sim.Control{Gas: 1, Steering: g.bodyNow(g.bodies[c.id]).Pos.Sub(g.own.Pos).Norm()}
		},
		watch: func(g *game) {
			body, ok := g.bodies[c.id]
			if !ok {
				return
			}
			now := g.bodyNow(body).Pos
			if c.last != (sim.Vec2{}) {
				step := now.Sub(c.last).Len()
				c.jump += float64(step)
				c.worstJump = max(c.worstJump, step)
			}
			c.last = now
			if v := g.crates[c.id]; v != nil && v.predicted {
				c.predicted++
				waiting[g.seq] = drawn{now, g.between(body).Pos}
			} else {
				c.released++
			}
		},
	}
}

func TestPushedCrateIsDrawnWhereTheTankPushesIt(t *testing.T) {
	for name, c := range map[string]struct {
		down, up func() int
		better   float64
	}{
		"no lag":  {constant(0), constant(0), 1},
		"150 ms":  {constant(5), constant(4), 3},
		"200 ms":  {constant(6), constant(6), 3},
		"jittery": {jitter(1, 3, 9), jitter(2, 3, 6), 2},
		"bad":     {badRoad(snapshotInterval, 1), badRoad(1, 2), 2},
	} {
		chase := &crateChase{}
		chase.session(t, c.down, c.up, 1500).play(t, 1500)
		off, late := chase.off/float64(chase.compared), chase.late/float64(chase.compared)
		t.Logf("%s: %d ticks predicted, %d not, off by %.2f, without prediction %.2f, worst step %.1f", name, chase.predicted, chase.released, off, late, chase.worstJump)
		if chase.compared < 300 || math.IsNaN(off) || off*c.better > late {
			t.Errorf("%s: the crate is off by %.2f in %d ticks, without prediction by %.2f", name, off, chase.compared, late)
		}
	}
}

func TestShotCrateIsDrawnWithoutDelay(t *testing.T) {
	for name, c := range map[string]struct {
		down, up func() int
		better   float64
	}{
		"200 ms": {constant(6), constant(6), 5},
		"bad":    {badRoad(snapshotInterval, 1), badRoad(1, 2), 2},
	} {
		chase := &crateChase{}
		session := chase.session(t, c.down, c.up, 0)
		ticks := 0
		session.control = func(g *game) sim.Control {
			ticks++
			return sim.Control{Attack: ticks > 200 && ticks < 700, RotateWeapon: true}
		}
		var end *game
		watch := session.watch
		session.watch = func(g *game) { watch(g); end = g }
		session.play(t, 1000)
		off, late := chase.off/float64(chase.compared), chase.late/float64(chase.compared)
		t.Logf("%s: %d ticks predicted, off by %.2f, without prediction %.2f, worst step %.1f", name, chase.predicted, off, late, chase.worstJump)
		if chase.compared < 50 || off*c.better > late {
			t.Errorf("%s: the crate is off by %.2f in %d ticks, without prediction by %.2f", name, off, chase.compared, late)
		}
		if len(end.crates) != 0 {
			t.Errorf("%s: %d crates are still apart from the server", name, len(end.crates))
		}
	}
}

func TestReleasedCrateReturnsToTheServer(t *testing.T) {
	chase := &crateChase{}
	session := chase.session(t, constant(6), constant(6), 700)
	var end *game
	watch := session.watch
	session.watch = func(g *game) { watch(g); end = g }
	session.play(t, 1000)
	if chase.predicted == 0 {
		t.Fatal("the crate was not pushed")
	}
	if len(end.crates) != 0 {
		t.Errorf("%d crates are still apart from the server", len(end.crates))
	}
	if got, want := end.bodyNow(end.bodies[chase.id]).Pos, chase.real[end.seq-14]; got.Sub(want).Len() > 0.5 {
		t.Errorf("the crate is at %v, the server has it at %v", got, want)
	}
}

func TestCrateBreaksWhereItIsDrawn(t *testing.T) {
	drawn := sim.Vec2{X: 40, Y: 5}
	g := &game{crates: map[uint32]*crateView{7: {predicted: true, state: sim.BodyState{Pos: drawn.Sub(sim.Vec2{X: 1})}, slip: sim.Vec2{X: 1}}}}
	if got := g.whereBroke(sim.Removed{ID: 7}).Pos; got != drawn {
		t.Errorf("a pushed crate breaks at %v, it is drawn at %v", got, drawn)
	}
	if got := g.whereBroke(sim.Removed{ID: 8, Pos: drawn}).Pos; got != drawn {
		t.Errorf("another crate breaks at %v", got)
	}
}
