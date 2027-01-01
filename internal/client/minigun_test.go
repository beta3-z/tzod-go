package client

import (
	"testing"

	"tzod/internal/protocol"
	"tzod/internal/sim"
)

func TestBarrelsSpinOnAfterTheFire(t *testing.T) {
	var m minigun
	turned := func(firing bool, seconds float32) (cells float32) {
		for range int(seconds * sim.TickRate) {
			before := m.phase
			if m.step(firing, sim.Step); m.phase < 0 || m.phase >= 1 {
				t.Fatalf("there is no picture for phase %v", m.phase)
			}
			step := m.phase - before
			if step < 0 {
				step++
			}
			if step > 0.45 {
				t.Fatalf("the barrels turn by %v in a frame and seem to turn back", step)
			}
			cells += step
		}
		return cells
	}
	if turned(false, 1) != 0 || m.glow() != 0 {
		t.Error("the barrels turn or glow before the first shot")
	}
	if turned(true, 2) < minigunTurn || m.speed != 1 || m.glow() != 1 {
		t.Errorf("after two seconds of fire: speed %v, glow %v", m.speed, m.glow())
	}
	if first, second := turned(false, 0.5), turned(false, 0.5); second <= 0 || second >= first {
		t.Errorf("the barrels do not slow down: %v, then %v", first, second)
	}
	if m.glow() == 0 {
		t.Error("the barrels are cold at once")
	}
	if turned(false, 3); m.speed != 0 || m.glow() != 0 {
		t.Errorf("the gun does not rest: speed %v, glow %v", m.speed, m.glow())
	}
}

func TestNewMinigunIsCold(t *testing.T) {
	g, own := predictedGame(t)
	own.Weapon, own.Flags = sim.KindMinigun, sim.FlagFiring
	tick := uint64(102)
	play := func() {
		for range 40 {
			g.receive(&protocol.Snapshot{Tick: tick, Bodies: []sim.BodyState{own}})
			g.step()
			g.step()
			tick += 2
		}
	}
	play()
	if g.tanks[own.ID].minigun.heat == 0 {
		t.Fatal("the gun is cold after the fire")
	}
	own.Weapon, own.Flags = sim.KindCannon, 0
	play()
	if g.tanks[own.ID].minigun != (minigun{}) {
		t.Error("the heat stays after a change of the weapon")
	}
}
