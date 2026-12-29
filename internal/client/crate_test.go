package client

import (
	"testing"

	"tzod/internal/mapfile"
	"tzod/internal/sim"
)

// TestStrongCratesLookDifferent compares the picture with what the world does,
// in the game and in the editor.
func TestStrongCratesLookDifferent(t *testing.T) {
	h, a := newHand(t)
	for _, name := range []string{"crate01", "crate02"} {
		if s := a.assets.sprites[name]; s == nil || s.width != block || s.height != block {
			t.Fatalf("no picture %s", name)
		}
	}
	for name, want := range map[string][2]int{"dm5": {10, 6}, "DM_Deck13": {0, 5}, "DM_Deck14": {2, 0}} {
		count := func(states func(func(sim.BodyState))) (n [2]int) {
			states(func(s sim.BodyState) {
				if s.Kind == sim.KindCrate {
					n[map[string]int{"crate01": 0, "crate02": 1}[crateSprite(s.HealthMax)]]++
				}
			})
			return n
		}
		world := must(sim.NewWorld(must(mapfile.Parse(must(a.assets.readMap(name)))), 1))
		if got := count(func(f func(sim.BodyState)) { world.Bodies(func(b *sim.Body) { f(b.State()) }) }); got != want {
			t.Errorf("%s in the game: %v, want %v", name, got, want)
		}
		if err := h.e.open(name); err != nil {
			t.Fatal(err)
		}
		if got := count(func(f func(sim.BodyState)) {
			for _, s := range h.e.view.bodies {
				f(s)
			}
		}); got != want {
			t.Errorf("%s in the editor: %v, want %v", name, got, want)
		}
	}
	if got := crateSprite(crateHealth(classOf("crate").brush())); got != "crate01" {
		t.Errorf("a new crate looks like %s", got)
	}
}
