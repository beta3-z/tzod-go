package client

import (
	"io/fs"
	"testing"

	"tzod/internal/sim"
)

func TestExtrasOfThemesAreOptional(t *testing.T) {
	classic := must(loadSprites(testData))
	for _, theme := range themes {
		g, tank := predictedGame(t)
		g.assets.sprites = must(loadTheme(testData, classic, theme.name))
		rich := theme.name != classicTheme
		count := func(act func()) int {
			g.effects = effects{}
			act()
			return len(g.effects.particles)
		}
		for name, act := range map[string]func(){
			"explosion": func() { g.fury(sim.KindExplosionBig, tank.Pos) },
			"dust":      func() { g.raiseDust(&tankView{}, tank, 35) },
			"shot":      func() { g.muzzleHaze(tank.Pos, tank.Dir) },
			"fire": func() {
				for range 100 {
					g.burn(tank, 0.1)
				}
			},
		} {
			if n := count(act); (n > 0) != rich {
				t.Errorf("%s: %s gives %d particles", theme.name, name, n)
			}
		}
		if n := count(func() { g.burn(tank, 0.9) }); n != 0 {
			t.Errorf("%s: a good tank burns", theme.name)
		}
	}
}

func TestThingsOnTheFloorStayInPlace(t *testing.T) {
	seen := map[uint32]int{}
	for x := range 100 {
		for y := range 100 {
			h := scatter(x-50, y-50)
			if h != scatter(x-50, y-50) {
				t.Fatal("a thing moves")
			}
			seen[h%100]++
		}
	}
	for part, n := range seen {
		if n < 50 || n > 160 {
			t.Errorf("%d of 10000 blocks have %d", n, part)
		}
	}
	for _, look := range decalLooks {
		if look < 0 || look >= groundDecals {
			t.Errorf("no thing %d", look)
		}
	}
}

func TestPickedLightHasColor(t *testing.T) {
	g, tank := predictedGame(t)
	g.receiveTank(tank)
	for kind, want := range map[sim.Kind]tint{sim.KindCannon: warmLight, sim.KindPlasma: greenLight, sim.KindGauss: blueLight} {
		g.effects = effects{}
		g.shoot(sim.Event{Type: sim.EventShoot, Kind: kind, ID: tank.ID, Dir: sim.Vec2{X: 1}})
		if len(g.effects.glows) != 1 || g.effects.glows[0].tone != want {
			t.Errorf("kind %d: %v", kind, g.effects.glows)
		}
	}
}

func (g *game) receiveTank(tank sim.BodyState) { g.tanks[tank.ID] = &tankView{drawn: tank} }

func TestShotsLightUpTheirBarrels(t *testing.T) {
	g, tank := predictedGame(t)
	g.assets.sprites = must(loadTheme(testData, must(loadSprites(testData)), usualTheme))
	for _, shot := range []struct {
		kind  sim.Kind
		count float32
		side  float32
	}{{sim.KindCannon, 0, 0}, {sim.KindGauss, 0, 5}, {sim.KindAutoCannon, 0, 9}, {sim.KindAutoCannon, 1, -9}} {
		tank.Weapon = shot.kind
		g.animateTank(tank.ID, tank, 1./60)
		g.effects = effects{}
		g.shoot(sim.Event{Type: sim.EventShoot, Kind: shot.kind, ID: tank.ID, Value: shot.count, Pos: tank.Pos, Dir: tank.Dir})
		barrel := tank.Pos.Add(tank.Dir.Mul(20)).Add(tank.Dir.Perp().Mul(shot.side))
		if at := g.effects.glows[0].pos; at.Sub(barrel).Len() > 1 {
			t.Errorf("%v lights up %v, its barrel is at %v", shot.kind, at, barrel)
		}
		if last := g.effects.particles[len(g.effects.particles)-1]; last.pos.Sub(barrel).Len() > 1 {
			t.Errorf("%v smokes at %v, its barrel is at %v", shot.kind, last.pos, barrel)
		}
	}
}

func TestGaussFlashIsOnTheBarrel(t *testing.T) {
	for _, theme := range themes {
		folder := "sprites"
		if theme.name != classicTheme {
			folder = "themes/" + theme.name
		}
		width, height, pixels, err := decodeTGA(must(fs.ReadFile(testData, folder+"/particle_gaussfire.tga")))
		if err != nil {
			t.Fatal(err)
		}
		var sum, light float32
		for i := 0; i < len(pixels); i += 4 {
			bright := float32(pixels[i]) + float32(pixels[i+1]) + float32(pixels[i+2])
			sum += bright * (float32(i/4/width) + 0.5)
			light += bright
		}
		if side := float32(height)/2 - sum/light; side < sim.GaussSide-1.5 || side > sim.GaussSide+1.5 {
			t.Errorf("%s: the flash is %.1f from the axis, the barrel is %d", theme.name, side, sim.GaussSide)
		}
	}
}

func TestHeavyTanksLeaveDeeperTracks(t *testing.T) {
	order := []struct {
		class  string
		weapon sim.Kind
	}{
		{sim.DefaultTankClass, sim.KindMinigun}, {sim.DefaultTankClass, sim.KindAutoCannon}, {sim.DefaultTankClass, 0},
		{sim.DefaultTankClass, sim.KindCannon}, {sim.DefaultTankClass, sim.KindRockets}, {sim.HeavyTankClass, 0},
	}
	last := float32(-1)
	for _, o := range order {
		depth := trackDepth(sim.GroundLoad(o.class, o.weapon))
		if depth <= last || depth > 1 {
			t.Errorf("a %s tank with weapon %d has tracks of depth %.2f after %.2f", o.class, o.weapon, depth, last)
		}
		last = depth
	}
	if depth := trackDepth(sim.GroundLoad("class of a script", 0)); depth != 0.5 {
		t.Errorf("an unknown class has tracks of depth %.2f", depth)
	}
	if usual := trackMark(0.5, false); usual.faint != 0 || usual.widen != 0 || usual.life != 12 {
		t.Errorf("a usual tank has other tracks in Classic: %+v", usual)
	}
	for _, depth := range []float32{0, 1} {
		if frame := trackMark(depth, true).frame; frame < 1 || frame > rutDepths {
			t.Errorf("depth %v has picture %d", depth, frame)
		}
	}
}
