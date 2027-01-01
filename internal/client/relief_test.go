package client

import (
	"testing"

	"github.com/hajimehoshi/ebiten/v2"

	"tzod/internal/protocol"
	"tzod/internal/sim"
)

func TestReliefIsOfTheSeenTank(t *testing.T) {
	g, own := predictedGame(t)
	g.assets.sprites = sprites{"launcher": {}, "skin/red": {}, "skin/blue": {}}
	if got := g.gunLook(sim.KindRockets); got != "launcher" {
		t.Errorf("rockets have the relief of %s", got)
	}
	for skin, want := range map[string]string{"blue": "skin/blue", "nothing": "skin/red"} {
		g.players[own.PlayerID] = protocol.Player{ID: own.PlayerID, Skin: skin}
		if got := g.skinOf(own); got != want {
			t.Errorf("%s looks like %s, want %s", skin, got, want)
		}
	}
	g.assets.sprites = sprites{}
	if got := g.gunLook(sim.KindRockets); got != "weap_ak47" {
		t.Errorf("rockets without a launcher have the relief of %s", got)
	}
}

func TestReliefTurnsWithItsThing(t *testing.T) {
	sheet := ebiten.NewImage(8, 4)
	s := &sprite{sheet: sheet, frames: []*ebiten.Image{sheet}, width: 8, height: 4, pivot: sim.Vec2{X: 4, Y: 2}}
	c := &canvas{dst: ebiten.NewImage(100, 100), sprites: sprites{reliefFolder + "crate": s}, detail: 2}
	r := &relief{}
	r.put(c, "crate", 0, sim.Vec2{X: 20, Y: 20}, sim.Vec2{Y: 1}, 0)
	r.put(c, "nothing", 0, sim.Vec2{X: 20, Y: 20}, toRight, 0)
	r.put(c, "crate", 0, sim.Vec2{X: 900, Y: 20}, toRight, 0)
	if len(r.quads.vertices) != 4 || len(r.quads.indices) != 6 {
		t.Fatalf("%d corners for one crate in sight", len(r.quads.vertices))
	}
	if v := r.quads.vertices[0]; v.DstX != 44 || v.DstY != 32 || v.Custom0 != 0 || v.Custom1 != 1 {
		t.Errorf("the first corner of a turned crate is at %v, %v, its light at %v, %v", v.DstX, v.DstY, v.Custom0, v.Custom1)
	}
}
