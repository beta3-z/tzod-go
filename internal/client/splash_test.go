package client

import (
	"testing"

	"tzod/internal/sim"
)

func TestExplosionNearWaterThrowsDrops(t *testing.T) {
	g := wetGame(t)
	for _, name := range []string{"foam_lace", "water_drop"} {
		g.assets.sprites[name] = &sprite{}
	}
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
