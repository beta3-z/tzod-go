package client

import (
	"image"
	"testing"

	"tzod/internal/sim"
)

func TestWavesReachTheShore(t *testing.T) {
	g := walledGame(t)
	g.water = map[[2]int]bool{{3, 3}: true, {4, 3}: true}
	area, any := g.seenWater(image.Pt(320, 320), sim.Vec2{})
	if want := image.Rect(2, 2, 6, 5); !any || area != want {
		t.Errorf("waves cover %v, want %v", area, want)
	}
	if _, any := g.seenWater(image.Pt(320, 320), sim.Vec2{X: 2000}); any {
		t.Error("waves are drawn without water")
	}
}

func TestWavesAreSlowAndSmooth(t *testing.T) {
	const fastest = 6
	for i, l := range append(waveLayers[:], surf) {
		for step := range 200 {
			clock, p := float32(step)*0.37, sim.Vec2{X: float32(step*53%700) - 200, Y: float32(step * 31 % 500)}
			if speed := l.source(p, clock+0.1).Sub(l.source(p, clock)).Len() / l.scale * 10; speed > fastest {
				t.Fatalf("layer %d moves %.1f a second", i, speed)
			}
			if gap := l.source(p.Add(sim.Vec2{X: waveStep}), clock).Sub(l.source(p, clock)).Len() / l.scale; gap > 2*waveStep {
				t.Fatalf("layer %d is torn: %v", i, gap)
			}
		}
	}
}
