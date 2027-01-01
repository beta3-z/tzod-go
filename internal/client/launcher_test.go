package client

import (
	"testing"

	"tzod/internal/sim"
)

func TestRocketsLeaveTheirSeats(t *testing.T) {
	v := &tankView{shotBy: sim.KindRockets, shots: 2, shotAt: 10}
	full := func(now float64) (n int) {
		for slot := range launcherSlots {
			if v.rocketIn(slot, now) == 1 {
				n++
			}
		}
		return n
	}
	if n := full(10.05); n != 3 {
		t.Errorf("%d rockets are left after the third shot", n)
	}
	v.shots = 5
	if n := full(10.05); n != 0 {
		t.Errorf("%d rockets are left after the last shot", n)
	}
	if n := full(11.3); n == 0 || n == launcherSlots {
		t.Errorf("%d rockets in the middle of the reload", n)
	}
	if n := full(12); n != launcherSlots {
		t.Errorf("%d rockets after the reload", n)
	}
	v.shotBoosted = true
	if n := full(10.05); n != launcherSlots {
		t.Errorf("%d rockets with a booster", n)
	}
	if other := (&tankView{shotBy: sim.KindCannon, shotAt: 10}); other.rocketIn(0, 10.05) != 1 {
		t.Error("a shot of another weapon empties the launcher")
	}
}

func TestRocketStartsFromItsSeat(t *testing.T) {
	tank, dir := sim.Vec2{X: 100, Y: 100}, sim.Vec2{X: 1}
	for slot := range launcherSlots {
		side := (0.5 - float32(slot)/(launcherSlots-1)) * 15
		start := tank.Add(dir.Mul(15)).Add(dir.Perp().Mul(side))
		seat := tank.Add(dir.Mul(rocketSeat)).Add(dir.Perp().Mul(seatOf(slot)))
		at, size := leavingLauncher(start, tank, dir, 0.7)
		if at.Sub(seat).Len() > 0.1 || size != 0.7 {
			t.Errorf("rocket %d starts at %v of size %v, its seat is %v", slot, at, size, seat)
		}
		last := at.X
		for far := float32(16); far < 90; far++ {
			now, _ := leavingLauncher(start.Add(dir.Mul(far-15)), tank, dir, 0.7)
			if step := now.X - last; step <= 0 || step > 2 {
				t.Fatalf("rocket %d jumps by %v", slot, step)
			}
			last = now.X
		}
		if at, size := leavingLauncher(start.Add(dir.Mul(70)), tank, dir, 0.7); at != start.Add(dir.Mul(70)) || size != 1 {
			t.Errorf("rocket %d is not in its place far away", slot)
		}
	}
}

func TestOwnPictureOfTheLauncherIsKept(t *testing.T) {
	all := sprites{"weap_ak47": {}, "launcher": {}}
	all.forgetLauncher(sprites{"skin/blue": {}})
	if all["launcher"] == nil {
		t.Error("a theme without the weapon loses the launcher")
	}
	all.forgetLauncher(sprites{"weap_ak47": {}})
	if all["launcher"] != nil {
		t.Error("the launcher hides the picture of the theme")
	}
}
