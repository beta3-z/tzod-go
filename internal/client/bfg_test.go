package client

import (
	"math"
	"testing"

	"tzod/internal/protocol"
	"tzod/internal/sim"
)

func TestBFGPumpsBeforeTheShot(t *testing.T) {
	v := &tankView{shotBy: sim.KindBFG, shotAt: 10}
	at := func(age float64) bfg { return v.bfg(10 + age) }
	last := float32(0)
	for age := 0.0; age < bfgPump; age += sim.Step {
		now := at(age)
		if now.pumped() < last || now.empty() != 0 {
			t.Fatalf("%.2f s: pumped %v after %v, empty %v", age, now.pumped(), last, now.empty())
		}
		last = now.pumped()
		for part := bfgRear; part < bfgWindow; part++ {
			if now.glow(part) < now.glow(part+1) {
				t.Fatalf("%.2f s: part %d glows before the one behind it", age, part+1)
			}
		}
	}
	if at(bfgPump).glow(bfgWindow) != 1 {
		t.Error("the window is not bright at the shot")
	}
	if at(bfgPump+1).pumped() != 0 {
		t.Error("the ball stays although the shot did not come")
	}
	v.shots = 1
	if now := at(0); now.pumped() != 0 || now.empty() != 1 || now.glow(bfgRear) != 1 {
		t.Errorf("right after the shot: pumped %v, empty %v, glow %v", now.pumped(), now.empty(), now.glow(bfgRear))
	}
	if now := at(bfgReload + 0.01); now.empty() != 0 || now.glow(bfgRear) != 0 {
		t.Error("the gun does not calm down until the next shot")
	}
	v.shots, v.shotBoosted = 0, true
	if at(0.3).pumped() != 0 {
		t.Error("a boosted gun shoots at once and has nothing to pump")
	}
	if other := (*tankView)(nil).bfg(1); other.empty() != 0 || other.glow(bfgRear) != 0 || !math.IsInf(other.age, 1) {
		t.Error("a gun that never shot glows")
	}
}

func TestPumpedBFGLightsTheFloor(t *testing.T) {
	g, own := predictedGame(t)
	own.Weapon = sim.KindBFG
	g.receive(&protocol.Snapshot{Tick: 102, Bodies: []sim.BodyState{own}})
	for range 30 {
		g.step()
	}
	lamps := func() int { return len(g.findLamps(nil)) }
	dark := lamps()
	g.shoot(sim.Event{Type: sim.EventShoot, Kind: sim.KindBFG, ID: own.ID})
	if lamps() != dark {
		t.Error("the gun flashes when it only begins to pump")
	}
	g.clock += bfgPump / 2
	if lamps() != dark+1 {
		t.Error("the growing ball gives no light")
	}
	g.shoot(sim.Event{Type: sim.EventShoot, Kind: sim.KindBFG, ID: own.ID, Value: 1, Dir: sim.Vec2{X: 1}})
	g.eachPumped(func(sim.Vec2, float32) { t.Error("the ball stays at the nose after the shot") })
}

func TestClawsHoldTheBallAndLetItGo(t *testing.T) {
	v := &tankView{shotBy: sim.KindBFG, shotAt: 10}
	last := float32(0)
	for age := 0.0; age < bfgPump; age += sim.Step {
		now := v.bfg(10 + age)
		open, back := now.claws(false)
		if open < last || open != now.pumped() || back != 0 {
			t.Fatalf("%.2f s: open by %v after %v with the ball at %v", age, open, last, now.pumped())
		}
		last = open
	}
	v.shots = 1
	if open, _ := v.bfg(10).claws(false); open != 1 {
		t.Errorf("the claws jump to %v at the shot", open)
	}
	if open, back := v.bfg(10 + clawSnap).claws(false); open <= 1.5 || back != 1 {
		t.Errorf("the claws do not let the ball go: %v, %v", open, back)
	}
	for age := clawSnap; age < 2; age += sim.Step {
		open, _ := v.bfg(10 + age + sim.Step).claws(false)
		if before, _ := v.bfg(10 + age).claws(false); open > before || before-open > 0.15 {
			t.Fatalf("%.2f s: the claws go from %v to %v", age, before, open)
		}
	}
	if open, back := v.bfg(10 + clawReturn).claws(false); open != 0 || back != 0 {
		t.Error("the claws do not close")
	}
	if open, _ := v.bfg(10).claws(true); open != 0 {
		t.Error("the claws of a boosted gun jump open")
	}
}

func TestClawsOpenOutwards(t *testing.T) {
	c := &canvas{}
	tip := func(side, open float32) (at sim.Vec2) {
		c.claw(func(pos, dir sim.Vec2) { at = pos.Add(sim.Vec2{X: 25, Y: 4.6 * side}.Rotate(dir)) }, sim.Vec2{}, sim.Vec2{X: 1}, side, open, 0)
		return at
	}
	for _, side := range [2]float32{-1, 1} {
		if still := tip(side, 0); still.Sub(sim.Vec2{X: 25, Y: 4.6 * side}).Len() > 0.001 {
			t.Errorf("a closed claw is at %v", still)
		}
		if half, full := tip(side, 0.5).Y*side, tip(side, 1).Y*side; half < 6 || full < half+2 {
			t.Errorf("side %v: the tip goes to %v, then %v", side, half, full)
		}
	}
}
