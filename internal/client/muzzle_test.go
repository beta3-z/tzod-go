package client

import (
	"slices"
	"testing"

	"tzod/internal/sim"
)

func TestEveryBarrelThatShootsFlashes(t *testing.T) {
	g := walledGame(t)
	g.assets.sprites = sprites{}
	v := &tankView{barrels: barrelsAtRest}
	g.tanks = map[uint32]*tankView{7: v}
	for _, x := range []struct {
		shot    float32
		boosted bool
		want    []float32
	}{{0, false, []float32{twinSide}}, {1, false, []float32{-twinSide}}, {2, true, []float32{-twinSide, twinSide}}} {
		g.shoot(sim.Event{Type: sim.EventShoot, Kind: sim.KindAutoCannon, ID: 7, Value: x.shot, Flag: x.boosted, Dir: sim.Vec2{X: 1}})
		if got := v.muzzles(); !slices.Equal(got, x.want) {
			t.Errorf("shot %v, boosted %v: flashes at %v, want %v", x.shot, x.boosted, got, x.want)
		}
	}
}
