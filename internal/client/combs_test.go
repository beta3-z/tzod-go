package client

import (
	"math"
	"testing"

	"tzod/internal/sim"
)

func TestCombsFillTheDome(t *testing.T) {
	d := newDome(29, 5.2)
	if len(d.combs) < 60 || len(d.combs) > 250 {
		t.Errorf("%d combs", len(d.combs))
	}
	for _, c := range d.combs {
		if c.flat.Len() > d.reach {
			t.Errorf("a comb at %v is out of the dome", c.flat)
		}
	}
}

func TestShieldAnswersWhereItIsHit(t *testing.T) {
	tank := sim.BodyState{Dir: sim.Direction(0.8)}
	v := &tankView{}
	from := sim.Direction(-1.3)
	v.strikeShield(tank, from, 40, 5)
	h := v.impacts[0]
	if back := h.dir.Rotate(tank.Dir); back.Sub(from).Len() > 0.001 {
		t.Errorf("the hit from %v is shown at %v", from, back)
	}
	near, far := float32(0.1), float32(math.Pi*0.7)
	if h.heat(near, 5.02) < 4*h.heat(far, 5.02) {
		t.Error("the whole shield flashes at once")
	}
	if early, late := h.heat(1.6, 5.02), h.heat(1.6, 5.125); late <= early {
		t.Errorf("the wave does not run: %v, then %v", early, late)
	}
	if h.heat(near, 5+impactTime+0.01) != 0 {
		t.Error("the shield never calms down")
	}
	for i := range 50 {
		v.strikeShield(tank, from, 1, 5+float64(i)*0.001)
	}
	if len(v.impacts) != mostImpacts {
		t.Errorf("%d hits are kept", len(v.impacts))
	}
}
