package client

import (
	"testing"

	"tzod/internal/sim"
)

func TestSoundsWithoutADeviceEndAtOnce(t *testing.T) {
	b := &soundBank{recent: map[string]int{}, sounds: map[string][]int16{"shot": {1, 2}}}
	b.play("shot", sim.Vec2{})
	engine := b.loop("shot")
	b.step()
	if len(b.voices) != 0 {
		t.Errorf("%d voices are left", len(b.voices))
	}
	engine.move(sim.Vec2{}, 1, 1)
	engine.stop()
}
