package client

import (
	"math"
	"testing"

	"tzod/internal/sim"
)

func TestShieldSparklesInPlaces(t *testing.T) {
	d := newDome(29, 5.2)
	glow := func(id uint32, clock float64) (lit, seen int, all []float32) {
		sparks := sparksOf(id, clock, false)
		all = d.rest(sparks[:])
		for _, heat := range all {
			if heat > 0 {
				lit++
			}
			if heat > 0.15 {
				seen++
			}
		}
		return lit, seen, all
	}
	for _, id := range []uint32{7, 8, 70000} {
		_, _, before := glow(id, 100)
		ever := make([]bool, len(d.combs))
		for tick := 1; tick < 1800; tick++ {
			lit, seen, now := glow(id, 100+float64(tick)/60)
			if seen < 4 || float32(lit) > mostLit*float32(len(d.combs)) {
				t.Fatalf("tank %d, tick %d: %d of %d combs are lit, %d well", id, tick, lit, len(d.combs), seen)
			}
			for n, heat := range now {
				if abs(heat-before[n]) > 0.2 {
					t.Fatalf("tank %d, tick %d: a comb jumps from %v to %v", id, tick, before[n], heat)
				}
				ever[n] = ever[n] || heat > 0.1
			}
			before = now
		}
		dark := 0
		for _, once := range ever {
			if !once {
				dark++
			}
		}
		if dark > len(ever)/10 {
			t.Errorf("tank %d: %d of %d combs are never lit", id, dark, len(ever))
		}
	}
}

func TestSparksComeInNoOrder(t *testing.T) {
	left, right, last := 0, 0, map[int]sim.Vec2{}
	var before sim.Vec2
	for tick := range 3600 {
		for i, s := range sparksOf(7, float64(tick)/60, false) {
			at := sim.Vec2{X: s.at[0], Y: s.at[1]}
			if at == last[i] {
				continue
			}
			last[i] = at
			if before.Cross(at) > 0 {
				left++
			} else {
				right++
			}
			before = at
		}
	}
	if all := left + right; left < all/3 || right < all/3 {
		t.Errorf("the sparks go round: %d to one side, %d to the other", left, right)
	}
}

func TestWaveOfAHitLightsCombs(t *testing.T) {
	h := impact{dir: sim.Vec2{X: 1}, at: 5, power: 1}
	const near, far = 0.2, 2.0
	if h.trail(near, 5.04) < 0.5 || h.trail(far, 5.04) != 0 {
		t.Error("the combs do not light up together with the wave")
	}
	if late := h.trail(far, 5+far/waveSpeed+0.05); late <= 0 || late >= h.trail(near, 5+near/waveSpeed+0.05) {
		t.Errorf("a far comb has light %v", late)
	}
	if after := h.trail(near, 5+impactTime+0.05); after < 0.1 {
		t.Errorf("the combs go out with the wave: %v", after)
	}
	if h.trail(near, 5+trailTime) != 0 {
		t.Error("the combs never go out")
	}
	if jump := h.trail(near, 5+trailTime-0.02); math.Abs(float64(jump)) > 0.05 {
		t.Errorf("the light ends at %v", jump)
	}
}

func BenchmarkSparkle(b *testing.B) {
	d := newDome(29, 5.2)
	for i := 0; b.Loop(); i++ {
		sparks := sparksOf(7, float64(i)/60, false)
		d.rest(sparks[:])
	}
}
