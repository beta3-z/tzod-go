package client

import (
	"testing"

	"tzod/internal/protocol"
	"tzod/internal/sim"
)

func TestBarrelsRecoilInTurn(t *testing.T) {
	g, own := predictedGame(t)
	own.Weapon = sim.KindAutoCannon
	g.receive(&protocol.Snapshot{Tick: 102, Bodies: []sim.BodyState{own}})
	for range 30 {
		g.step()
	}
	v := g.tanks[own.ID]
	if v.barrels != barrelsAtRest {
		t.Fatal("the barrels move before the first shot")
	}
	shoot := func(shots float32, boosted bool) {
		g.clock++
		g.shoot(sim.Event{Type: sim.EventShoot, Kind: sim.KindAutoCannon, ID: own.ID, Value: shots, Flag: boosted})
	}
	for shots := range 6 {
		shoot(float32(shots), false)
		fired := 1 - shots%2
		if v.barrels[fired] != g.clock || v.barrels[1-fired] == g.clock {
			t.Errorf("shot %d moves the wrong barrel: %v at %v", shots, v.barrels, g.clock)
		}
		if on := v.shotOffset > 0; on != (fired == 1) {
			t.Errorf("shot %d has its flash at the other barrel", shots)
		}
	}
	if shoot(0, true); v.barrels != (barrels{g.clock, g.clock}) {
		t.Error("a boosted gun shoots from both barrels")
	}
}

func TestRecoilEndsBeforeTheNextShot(t *testing.T) {
	const period = 0.135
	for _, c := range []struct {
		boosted bool
		next    float64
	}{{false, 2 * period}, {true, period}} {
		if recoil(recoilKick, c.boosted) != 1 || recoil(c.next-sim.Step, c.boosted) != 0 || recoil(-1, c.boosted) != 0 {
			t.Errorf("boosted %v: the barrel does not go in and back", c.boosted)
		}
		for age, last := recoilKick, float32(1); age < c.next; age += 0.005 {
			now := recoil(age, c.boosted)
			if now > last || last-now > 0.15 {
				t.Errorf("boosted %v: the barrel jumps from %v to %v", c.boosted, last, now)
			}
			last = now
		}
	}
}
