package client

import (
	"testing"

	"tzod/internal/protocol"
	"tzod/internal/sim"
)

func TestLightningStartsFromTheShownTank(t *testing.T) {
	g, own := predictedGame(t)
	g.receive(&protocol.Snapshot{Tick: 102, Bodies: []sim.BodyState{own}})
	for range 30 {
		g.step()
	}
	g.own.Pos = own.Pos.Add(sim.Vec2{X: 40})
	g.event(sim.Event{Type: sim.EventShock, ID: own.ID, Body: 999, Pos: own.Pos, Dir: sim.Vec2{X: 500, Y: 300}})
	beam := g.effects.glows[len(g.effects.glows)-1]
	if want := g.ownNow().Pos; beam.pos != want || beam.to != (sim.Vec2{X: 500, Y: 300}) {
		t.Errorf("the lightning is from %v to %v, the tank is at %v", beam.pos, beam.to, want)
	}
}
