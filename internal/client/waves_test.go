package client

import (
	"image"
	"slices"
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

func TestFarLampsLeaveGlintsToNearOnes(t *testing.T) {
	size, origin := image.Pt(320, 320), sim.Vec2{X: 1000}
	lamps := []shiner{{pos: sim.Vec2{X: 1100, Y: 100}, radius: 50, power: 0.1}, {pos: sim.Vec2{X: 960, Y: 100}, radius: 50, power: 0.1}}
	for range 2 * mostGlints {
		lamps = append(lamps, shiner{pos: sim.Vec2{X: 9000}, radius: 300, power: 1})
	}
	if got := brightestOver(lamps, size, origin); len(got) != 2 {
		t.Errorf("%d lamps shine on the water in sight, want 2", len(got))
	}
	near := slices.Repeat([]shiner{{pos: origin, radius: 50, power: 1}}, 2*mostGlints)
	if got := brightestOver(near, size, origin); len(got) != mostGlints {
		t.Errorf("%d glints", len(got))
	}
}

func wetGame(t *testing.T) *game {
	g := walledGame(t)
	g.water, g.assets.sprites = map[[2]int]bool{}, sprites{"water_wet": {}}
	for y := 3; y < 9; y++ {
		for x := 3; x < 9; x++ {
			g.water[[2]int{x, y}] = x != 6 || y != 6
			if x == 6 && y == 6 {
				delete(g.water, [2]int{x, y})
			}
		}
	}
	return g
}

func (p *pool) energy() (sum float64) {
	for i, h := range p.level {
		sum += float64(h*h + p.speed[i]*p.speed[i])
	}
	return sum
}

func TestShoreOfWaterIsKnown(t *testing.T) {
	g := walledGame(t)
	g.water = map[[2]int]bool{{3, 3}: true}
	for _, x := range []struct {
		p   sim.Vec2
		wet bool
	}{{cell(3, 3), true}, {sim.Vec2{X: 92, Y: 110}, true}, {sim.Vec2{X: 86, Y: 110}, false}, {sim.Vec2{X: 90, Y: 90}, false}, {cell(6, 6), false}} {
		if got := g.inWater(x.p); got != x.wet {
			t.Errorf("%v in water: %v", x.p, got)
		}
	}
}

func TestRipplesSpreadAndRest(t *testing.T) {
	g := wetGame(t)
	g.ready()
	p := &g.pool
	p.lift(cell(4, 4), 10, 0.3)
	p.step()
	start := p.awake
	for range 40 {
		p.step()
	}
	if p.awake.Dx() <= start.Dx()+10 {
		t.Errorf("ripples stay in %v after %v", p.awake, start)
	}
	for i, wet := range p.wet {
		if !wet && (p.level[i] != 0 || p.speed[i] != 0) {
			t.Fatal("ripples come ashore")
		}
	}
	last := p.energy()
	for range 1200 {
		p.step()
	}
	if now := p.energy(); !p.awake.Empty() || now > last/100 {
		t.Errorf("ripples never rest: %v, energy %v after %v", p.awake, now, last)
	}
}

func TestHeavyTanksStirMore(t *testing.T) {
	drive := func(weapon sim.Kind, x float32) float64 {
		g := wetGame(t)
		v, s := &tankView{lastDir: sim.Vec2{Y: 1}}, sim.BodyState{Weapon: weapon, Dir: sim.Vec2{Y: 1}, Pos: sim.Vec2{X: x, Y: 110}}
		for range 30 {
			was := s.Pos
			s.Pos.Y += 3
			g.stirWater(v, s, was)
			g.pool.step()
		}
		return g.pool.energy()
	}
	last := 0.
	for _, weapon := range []sim.Kind{sim.KindMinigun, sim.KindAutoCannon, sim.KindCannon, sim.KindRockets, sim.KindRam} {
		now := drive(weapon, 78)
		if now <= last {
			t.Errorf("weapon %d stirs %v after %v", weapon, now, last)
		}
		last = now
	}
	if dry := drive(sim.KindRam, 20); dry != 0 {
		t.Errorf("a tank on dry land stirs the water: %v", dry)
	}
}

func TestHugeLakeHasNoRipples(t *testing.T) {
	g := wetGame(t)
	g.water[[2]int{400, 400}] = true
	g.burstWater(cell(4, 4), 60, 10)
	g.pool.step()
	if g.ready() || len(g.pool.level) != 0 {
		t.Errorf("%d cells for a huge lake", len(g.pool.level))
	}
}

func BenchmarkRipples(b *testing.B) {
	g := walledGame(b)
	g.assets.sprites = sprites{"water_wet": {}}
	g.water = map[[2]int]bool{}
	for y := range 24 {
		for x := range 43 {
			g.water[[2]int{x, y}] = true
		}
	}
	g.fillPool()
	p := &g.pool
	for b.Loop() {
		p.lift(cell(3, 3), 10, 0.2)
		p.lift(cell(40, 21), 10, 0.2)
		p.step()
	}
}
