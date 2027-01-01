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

func TestWavesWorkOnAMapOfAnySize(t *testing.T) {
	g := wetGame(t)
	for at := range g.water {
		g.water[[2]int{at[0] + 400, at[1] + 400}] = true
	}
	for _, at := range []int{4, 404} {
		g.camera = cell(at, at)
		if g.ready(); len(g.pool.level) > 1<<20 {
			t.Errorf("%d cells", len(g.pool.level))
		}
		g.pool.lift(cell(at, at), 10, 0.3)
		if !g.pool.stirred(cell(at, at)) {
			t.Errorf("no waves at %d", at)
		}
	}
	for i, wet := range g.pool.wet {
		x, y := i%g.pool.width, i/g.pool.width
		p := sim.Vec2{X: (float32(g.pool.left+x) + 0.5) * poolCell, Y: (float32(g.pool.top+y) + 0.5) * poolCell}
		if wet != g.inWater(p) {
			t.Fatalf("%v is wet: %v", p, wet)
		}
	}
}

func TestWavesStayWhenTheCameraMoves(t *testing.T) {
	g := walledGame(t)
	g.water, g.assets.sprites = map[[2]int]bool{}, sprites{"water_wet": {}}
	for y := range 60 {
		for x := range 200 {
			g.water[[2]int{x, y}] = true
		}
	}
	g.camera = cell(50, 30)
	g.ready()
	g.pool.lift(cell(60, 30), 10, 0.3)
	g.stepPool()
	before, energy := g.pool.left, g.pool.energy()
	g.camera = cell(70, 30)
	g.ready()
	if g.pool.left == before {
		t.Fatal("the grid does not follow the camera")
	}
	if !g.pool.stirred(cell(60, 30)) || abs(float32(g.pool.energy()/energy-1)) > 0.01 {
		t.Errorf("energy %v after %v", g.pool.energy(), energy)
	}
	at := &g.pool.level[0]
	g.camera = cell(71, 30)
	if g.ready(); at != &g.pool.level[0] {
		t.Error("a small move makes the grid again")
	}
	g.water = map[[2]int]bool{{900, 900}: true}
	g.pool.blasts = []blast{{at: cell(60, 30), reach: 100}}
	g.stepPool()
	if g.ready() || g.pool.busy() {
		t.Error("waves without water in sight are not forgotten")
	}
	g.camera = cell(900, 900)
	if !g.ready() {
		t.Error("no waves after the camera comes to the water")
	}
}

func BenchmarkPoolFollowsTheCamera(b *testing.B) {
	g := walledGame(b)
	g.assets.sprites = sprites{"water_wet": {}}
	g.water = map[[2]int]bool{}
	for y := range 130 {
		for x := range 194 {
			g.water[[2]int{x, y}] = true
		}
	}
	for i := 0; b.Loop(); i++ {
		g.camera = cell(60+i%2*60, 60)
		g.fillPool()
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
	g.camera = cell(21, 12)
	g.fillPool()
	p := &g.pool
	for b.Loop() {
		p.lift(cell(3, 3), 10, 0.2)
		p.lift(cell(40, 21), 10, 0.2)
		p.step()
	}
}

func TestABlastGoesOnWhenTheCameraMoves(t *testing.T) {
	reach := func(moves bool) (front float32, energy float64) {
		g := walledGame(t)
		g.water, g.assets.sprites = map[[2]int]bool{}, sprites{"water_wet": {}, "water_drop": {}}
		for y := range 60 {
			for x := range 200 {
				g.water[[2]int{x, y}] = true
			}
		}
		g.camera = cell(60, 30)
		g.burstWater(cell(66, 30), 115, 0)
		for range 3 {
			g.stepPool()
		}
		left := g.pool.left
		if moves {
			g.camera = cell(72, 30)
		}
		for range 9 {
			g.stepPool()
		}
		if moved := g.pool.left != left; moved != moves {
			t.Fatalf("the grid has moved: %v", moved)
		}
		if len(g.pool.blasts) != 1 {
			t.Fatalf("%d blasts", len(g.pool.blasts))
		}
		return g.pool.blasts[0].front, g.pool.energy()
	}
	front, energy := reach(false)
	movedFront, movedEnergy := reach(true)
	if front != movedFront || movedEnergy < energy*0.99 || movedEnergy > energy*1.01 {
		t.Errorf("the wave is at %v with energy %v, without the camera at %v with %v", movedFront, movedEnergy, front, energy)
	}
}
