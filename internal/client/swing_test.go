package client

import (
	"math"
	"testing"

	"tzod/internal/protocol"
	"tzod/internal/sim"
)

func TestTurnOfTheTankIsCorrectedSmoothly(t *testing.T) {
	const pushed, still = 0.3, 0.02
	g, tank := predictedGame(t)
	tank.Pos = sim.Vec2{X: 1000, Y: 700}
	tick := uint64(102)
	for range 10 {
		g.receive(&protocol.Snapshot{Tick: tick, InputSeq: g.seq, Bodies: []sim.BodyState{tank}})
		tick += 2
		for range 2 {
			g.control(sim.Control{})
			g.step()
		}
	}
	drawn := func() float32 { return mixAngle(0, g.bodyNow(g.bodies[tank.ID]).Dir.Angle(), 1) }
	before := drawn()

	tank.Dir = sim.Direction(pushed)
	g.receive(&protocol.Snapshot{Tick: tick, InputSeq: g.seq, Bodies: []sim.BodyState{tank}})
	if jump := math.Abs(float64(drawn() - before)); jump > still {
		t.Errorf("the tank turns by %.2f at once", jump)
	}
	if got := g.own.Dir.Angle(); math.Abs(float64(got-pushed)) > still {
		t.Errorf("the prediction has the angle %.2f, the server %.2f", got, pushed)
	}
	last := drawn()
	for range 40 {
		g.control(sim.Control{})
		g.step()
		now := drawn()
		if step := float64(now - last); step < 0 || step > 0.06 {
			t.Fatalf("a step of %.3f", step)
		}
		last = now
	}
	if math.Abs(float64(last-pushed)) > still {
		t.Errorf("the tank stays at %.2f instead of %.2f", last, pushed)
	}
}
