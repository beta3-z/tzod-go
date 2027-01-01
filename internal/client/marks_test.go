package client

import (
	"image"
	"testing"

	"github.com/hajimehoshi/ebiten/v2"

	"tzod/internal/sim"
)

func watched() *effects { return &effects{sight: image.Rect(0, 0, 1000, 700)} }

func TestEffectsFarFromTheScreenAreNotMade(t *testing.T) {
	f := watched()
	for _, x := range []struct {
		at   float32
		made int
	}{{500, 1}, {1000 + attention - 1, 1}, {1000 + attention + 1, 0}, {9000, 0}} {
		f.particles = nil
		f.smoke(sim.Vec2{X: x.at, Y: 300}, smokeSpeed, 1)
		if len(f.particles) != x.made {
			t.Errorf("smoke at %v: %d particles", x.at, len(f.particles))
		}
	}
	unseen := &effects{}
	if unseen.smoke(sim.Vec2{X: 9000}, smokeSpeed, 1); len(unseen.particles) != 1 {
		t.Error("nothing is made before the first frame")
	}
}

func TestMarksOfAFarBattleStay(t *testing.T) {
	f, far := watched(), sim.Vec2{X: 9000, Y: 9000}
	f.explosion(sim.KindExplosionBig, far)
	if len(f.particles) != 0 || len(f.glows) != 0 || len(f.marks) != 1 {
		t.Fatalf("%d particles, %d lights and %d marks of a far explosion", len(f.particles), len(f.glows), len(f.marks))
	}
	for range 19 * sim.TickRate {
		f.step(sim.Step)
	}
	if len(f.marks) != 1 || f.marks[0].ageAt(f.clock) < 18.9 {
		t.Fatal("the mark is gone too early or does not age")
	}
	for range 2 * sim.TickRate {
		f.step(sim.Step)
	}
	if len(f.marks) != 0 {
		t.Error("the mark stays for ever")
	}
}

func TestFarMarksAreForgottenFirst(t *testing.T) {
	f := watched()
	leave := func(x float32) {
		f.add(particle{pos: sim.Vec2{X: x, Y: 300}, sprite: "cat_track", life: 16, layer: layerGround})
	}
	near := 0
	for i := range 2 * mostMarks {
		if i%40 == 0 {
			near++
			leave(500)
		} else {
			leave(9000)
		}
	}
	kept := 0
	for _, m := range f.marks {
		if m.pos.X == 500 {
			kept++
		}
	}
	if len(f.marks) > mostMarks || kept != near {
		t.Errorf("%d marks, %d of %d near ones", len(f.marks), kept, near)
	}
	for range 2 * mostMarks {
		leave(600)
	}
	if last := f.marks[len(f.marks)-1]; len(f.marks) > mostMarks || last.pos.X != 600 {
		t.Errorf("%d marks, the last is at %v", len(f.marks), last.pos)
	}
}

func TestOnePictureIsDrawnAtOnce(t *testing.T) {
	sheet := ebiten.NewImage(8, 4)
	s := &sprite{sheet: sheet, frames: []*ebiten.Image{sheet}, width: 8, height: 4, pivot: sim.Vec2{X: 4, Y: 2}}
	c := &canvas{dst: ebiten.NewImage(100, 100), sprites: sprites{"cat_track": s}}
	var b batch
	for i := range 5 {
		b.particle(c, &particle{pos: sim.Vec2{X: float32(20 * i), Y: 50}, dir: toRight, sprite: "cat_track", age: 4, life: 8, fade: true})
	}
	b.particle(c, &particle{pos: sim.Vec2{X: 900}, dir: toRight, sprite: "cat_track", life: 8})
	if len(b.vertices) != 20 || b.vertices[0].ColorR != 0.5 || b.vertices[0].ColorA != 0.5 {
		t.Errorf("%d corners, the first is %v", len(b.vertices), b.vertices[0])
	}
	if b.flush(c); len(b.vertices) != 0 {
		t.Error("the marks are drawn again")
	}
}

func TestLightReachesTheScreenFromAfar(t *testing.T) {
	const edge = 1000 + attention
	for _, x := range []struct {
		g    glow
		made int
	}{
		{glow{pos: sim.Vec2{X: edge + 200}, radius: 300}, 1},
		{glow{pos: sim.Vec2{X: edge + 400}, radius: 300}, 0},
		{glow{pos: sim.Vec2{X: edge + 400}, to: sim.Vec2{X: 900}, radius: 100, beam: true}, 1},
	} {
		f := watched()
		if f.shine(x.g); len(f.glows) != x.made {
			t.Errorf("%v: %d lights", x.g, len(f.glows))
		}
	}
}

func TestFarGeneratorsDoNothing(t *testing.T) {
	g := walledGame(t)
	g.assets.sprites = must(loadTheme(testData, must(loadSprites(testData)), usualTheme))
	g.tanks = map[uint32]*tankView{}
	tank := sim.BodyState{ID: 7, Kind: sim.KindTank, Pos: sim.Vec2{X: 9000, Y: 300}, Dir: sim.Vec2{X: 1}, Weapon: sim.KindRam}
	effects := map[string]func(){
		"explosion": func() { g.effects.explosion(sim.KindExplosionBig, tank.Pos) },
		"fury":      func() { g.fury(sim.KindExplosionBig, tank.Pos) },
		"ram":       func() { g.ramJets(tank) },
		"ring":      func() { g.effects.ring(tank.Pos) },
		"spray":     func() { g.effects.spray(tank.Pos, tank.Dir, "particle_trace", 60, 1, 50, 50, 1, 1) },
		"shield":    func() { g.shieldHit(sim.Event{ID: 7, Pos: tank.Pos, Dir: tank.Dir}) },
	}
	for name, make := range effects {
		g.effects = *watched()
		make()
		if p, l := len(g.effects.particles), len(g.effects.glows); p+l != 0 {
			t.Errorf("%s: %d particles and %d lights far away", name, p, l)
		}
		tank.Pos.X = 500
		make()
		if len(g.effects.particles) == 0 {
			t.Errorf("%s: nothing near the screen", name)
		}
		tank.Pos.X = 9000
	}
}

func BenchmarkFarExplosion(b *testing.B) {
	for b.Loop() {
		f := watched()
		f.explosion(sim.KindExplosionBig, sim.Vec2{X: 9000})
	}
}
