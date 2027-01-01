package sim

import "testing"

func takeShock(w *World, b *Body) { w.attach(w.addPickup(w.newPickup(w.newID(), KindShock, b.Pos)), b) }

func TestLightningStartsFromTheTank(t *testing.T) {
	w := emptyWorld(t)
	owner := putTank(w, "default", Vec2{300, 300}, Vec2{1, 0})
	target := putTank(w, "default", Vec2{700, 500}, Vec2{1, 0})
	takeShock(w, owner)
	owner.tank.control.Gas = 1
	for range 2 * TickRate {
		w.Step()
		for _, e := range w.events {
			if e.Type != EventShock {
				continue
			}
			if e.Pos.Sub(Vec2{300, 300}).Len() < 50 || e.Pos.Sub(owner.Pos).Len() > 5 || e.ID != owner.ID || e.Body != target.ID {
				t.Errorf("the lightning is %+v, the tank is at %v", e, owner.Pos)
			}
			if !target.dead || owner.dead {
				t.Errorf("target dead: %v, owner dead: %v", target.dead, owner.dead)
			}
			return
		}
	}
	t.Error("no lightning")
}

func TestLightningWithoutTargetKillsItsOwner(t *testing.T) {
	w := emptyWorld(t)
	owner := putTank(w, "default", Vec2{300, 300}, Vec2{1, 0})
	player := owner.tank.player
	hidden := putTank(w, "default", Vec2{600, 300}, Vec2{1, 0})
	for y := float32(16); y < 700; y += BlockSize {
		put(w, KindConcrete, Vec2{464, y})
	}
	takeShock(w, owner)
	run(w, TickRate)
	if owner.dead {
		t.Fatal("the tank explodes too early")
	}
	run(w, TickRate)
	if !owner.dead || hidden.dead || player.Deaths != 1 || player.Score >= 0 {
		t.Errorf("owner dead: %v, the one behind the wall: %v, deaths %d, score %d", owner.dead, hidden.dead, player.Deaths, player.Score)
	}
	if owner.tank.shocks != 0 {
		t.Error("the charge stays on the tank")
	}
}
