package client

import (
	"slices"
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

func TestSoundsWaitDuringThePause(t *testing.T) {
	b := &soundBank{recent: map[string]int{}, sounds: map[string][]int16{"engine": {1000, 2000, 3000, 4000}}, volume: 1}
	engine := b.start("engine", sim.Vec2{}, 1, true)
	read := func() (loud bool) {
		out := make([]byte, 8)
		if n, err := engine.Read(out); n != len(out) || err != nil {
			t.Fatalf("the sound ends: %d, %v", n, err)
		}
		return slices.ContainsFunc(out, func(x byte) bool { return x != 0 })
	}
	if !read() {
		t.Error("the engine is silent")
	}
	at := engine.at
	b.hold(true)
	if read() || engine.at != at {
		t.Error("the engine is heard in the pause")
	}
	b.hold(false)
	if !read() {
		t.Error("the engine is silent after the pause")
	}
}
