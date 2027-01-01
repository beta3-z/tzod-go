package client

import (
	"math"
	"testing"

	"tzod/internal/sim"
)

func TestDiskIsInPlaceBeforeTheNextShot(t *testing.T) {
	const reload = 0.5
	if diskIn(0) != 0 || diskIn(reload) != 1 || diskIn(math.Inf(1)) != 1 {
		t.Errorf("the disk: %v at the shot, %v at the next one, %v at rest", diskIn(0), diskIn(reload), diskIn(math.Inf(1)))
	}
}

func TestRamGoesOutAndBack(t *testing.T) {
	var m motion
	run := func(firing bool, seconds float64) {
		for at := 0.0; at < seconds; at += sim.Step {
			m.ram(firing, sim.Step)
		}
	}
	if run(true, 0.3); m.push != 1 || m.heat != 1 {
		t.Errorf("working: %+v", m)
	}
	if run(false, 0.5); m.push != 0 || m.heat == 0 {
		t.Errorf("right after: %+v", m)
	}
	if run(false, 2); m.heat != 0 {
		t.Errorf("long after: %+v", m)
	}
}

func TestGunsForgetTheMotionOfOthers(t *testing.T) {
	g, own := predictedGame(t)
	v := &tankView{motion: motion{heat: 1, push: 1}}
	own.Weapon = sim.KindCannon
	g.moveGun(v, own, true, sim.Step)
	if v.motion != (motion{}) {
		t.Errorf("another gun keeps %+v", v.motion)
	}
}

func TestClawsTrembleOnlyUnderLoad(t *testing.T) {
	most := func(from, to float64) (shake float32) {
		for age := from; age < to; age += 0.002 {
			shake = max(shake, abs(bfg{pumping: true, age: age}.tremble()))
		}
		return shake
	}
	if begin, end := most(0, 0.25), most(0.6, bfgPump); begin > 0.01 || end < 0.05 {
		t.Errorf("the claws tremble by %v and then by %v", begin, end)
	}
	if (bfg{age: 0.1}).tremble() != 0 {
		t.Error("the claws tremble after the shot")
	}
}
