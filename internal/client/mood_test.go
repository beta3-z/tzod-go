package client

import (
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
