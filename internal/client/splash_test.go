package client

import (
	"testing"

	"tzod/internal/sim"
)

func TestExplosionNearWaterThrowsDrops(t *testing.T) {
	g := wetGame(t)
	g.assets.sprites["water_drop"] = &sprite{}
	g.assets.sprites["water_wet"] = &sprite{}
	g.burstWater(cell(14, 14), 60, 60)
	if len(g.drops) != 0 || len(g.effects.particles) != 0 {
		t.Error("an explosion far from the water throws water")
	}
	g.burstWater(sim.Vec2{X: 80, Y: 150}, 78, 120)
	if len(g.drops) < 20 {
		t.Fatalf("%d drops", len(g.drops))
	}
	for _, d := range g.drops {
		if d.vel.Dot(d.pos.Sub(sim.Vec2{X: 80, Y: 150})) < 0 {
			t.Errorf("a drop at %v flies %v, to the explosion", d.pos, d.vel)
		}
	}
	g.effects.particles = nil
	if high, low := (drop{height: 40}), (drop{height: 2}); high.nearness() <= low.nearness() {
		t.Error("a high drop is not bigger than a low one")
	}
	highest := float32(0)
	for range 240 {
		g.stepDrops(1. / 60)
		for _, d := range g.drops {
			highest = max(highest, d.height)
		}
	}
	if len(g.drops) != 0 || highest < 10 {
		t.Errorf("%d drops never land, the highest was at %.0f", len(g.drops), highest)
	}
	dry := 0
	for _, p := range g.effects.particles {
		if p.sprite == "wet_spot" {
			if dry++; g.inWater(p.pos) {
				t.Error("a wet spot on the water")
			}
		}
	}
	if dry == 0 || g.pool.awake.Empty() && len(g.pool.level) == 0 {
		t.Errorf("%d drops wet the ground", dry)
	}
	for range 50 {
		g.burstWater(cell(4, 4), 78, 60)
	}
	if len(g.drops) > mostDrops {
		t.Errorf("%d drops at once", len(g.drops))
	}
}

func TestExplosionPushesTheWater(t *testing.T) {
	g := wetGame(t)
	g.assets.sprites["water_drop"], g.assets.sprites["water_wet"] = &sprite{}, &sprite{}
	g.burstWater(sim.Vec2{X: 80, Y: 150}, 78, 0)
	deepest, highest := float32(0), float32(0)
	for tick := range 40 {
		g.pool.step()
		if near := (sim.Vec2{X: 150, Y: 150}); tick == 8 && !g.pool.stirred(near) {
			t.Error("the water lags behind the explosion")
		}
		for _, h := range g.pool.level {
			deepest, highest = min(deepest, h), max(highest, h)
		}
	}
	if deepest > -0.05 || highest < 0.05 {
		t.Errorf("the water goes from %v to %v", deepest, highest)
	}
	for range 600 {
		g.pool.step()
	}
	if !g.pool.awake.Empty() || len(g.pool.blasts) != 0 {
		t.Error("the water does not calm down")
	}
}

func (p *pool) stirred(at sim.Vec2) bool {
	x, y := int(at.X/poolCell)-p.left, int(at.Y/poolCell)-p.top
	h := p.level[y*p.width+x]
	return h > 0.02 || h < -0.02
}

func TestHeightsSurviveStorage(t *testing.T) {
	stored := func(height float32) float32 {
		v := storedHeight(height)
		if v>>24 != 255 {
			t.Fatalf("%v is stored as dry land", height)
		}
		return float32(v&255<<8|v>>8&255)/65535*4 - 2
	}
	for _, height := range []float32{0, 0.006, -0.006, 0.3, -0.7, 1.99, -2} {
		if got := stored(height); abs(got-height) > 0.0001 {
			t.Errorf("%v becomes %v", height, got)
		}
	}
	if stored(50) != 2 || stored(-50) != -2 {
		t.Errorf("huge waves become %v and %v", stored(50), stored(-50))
	}
}
