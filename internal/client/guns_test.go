package client

import (
	"math"
	"testing"

	"github.com/hajimehoshi/ebiten/v2"

	"tzod/internal/sim"
)

func finite(list ...float32) bool {
	for _, x := range list {
		if math.IsNaN(float64(x)) || math.IsInf(float64(x), 0) {
			return false
		}
	}
	return true
}

func (s stroke) finite() bool {
	return finite(s.pos.X, s.pos.Y, s.dir.X, s.dir.Y, s.width, s.height, s.tone.r, s.tone.g, s.tone.b, s.tone.a)
}

func (s stroke) samePlace(other stroke) bool {
	return s.pos.Sub(other.pos).Len() < 0.01 && abs(s.width-other.width) < 0.01 && abs(s.height-other.height) < 0.01
}

func gunStrokes(t *testing.T, g *game, dst *ebiten.Image, s sim.BodyState, when string) (list []stroke) {
	t.Helper()
	c := &canvas{dst: dst, sprites: g.assets.sprites, origin: s.Pos.Sub(sim.Vec2{X: 64, Y: 64})}
	c.watch = func(s stroke) { list = append(list, s) }
	g.drawGun(c, s)
	g.drawFlash(c, s)
	for _, s := range list {
		if !s.finite() {
			t.Fatalf("%s: a part is drawn at %+v", when, s)
		}
	}
	return list
}

func TestGunsLookTheSameBeforeAndLongAfterTheShot(t *testing.T) {
	const pause, calm = 0.7, 6
	classic := must(loadSprites(testData))
	dst := ebiten.NewImage(128, 128)
	for _, theme := range themes {
		looks := must(loadTheme(testData, classic, theme.name))
		for gun := range gunSprites {
			for _, boosted := range []bool{false, true} {
				name := theme.name + ", " + gunSprites[gun]
				if boosted {
					name += ", boosted"
				}
				t.Run(name, func(t *testing.T) {
					g, tank := predictedGame(t)
					g.assets.sprites = looks
					tank.ID, tank.PlayerID, tank.Weapon = 50, 9, gun
					run := func(seconds float64) {
						for at := 0.0; at < seconds; at += sim.Step {
							g.clock += sim.Step
							g.animateTank(tank.ID, tank, sim.Step)
							gunStrokes(t, g, dst, tank, "in motion")
						}
					}
					shoot := func(number float32) {
						g.shoot(sim.Event{Type: sim.EventShoot, Kind: gun, ID: tank.ID, Flag: boosted, Value: number, Dir: tank.Dir, Pos: tank.Pos})
					}
					g.animateTank(tank.ID, tank, sim.Step)
					clock := g.clock
					fresh := gunStrokes(t, g, dst, tank, "just taken")

					tank.Flags |= sim.FlagFiring
					shoot(0)
					run(pause)
					shoot(1)
					tank.Flags &^= sim.FlagFiring
					run(calm)

					v := g.tanks[tank.ID]
					v.shotAt -= g.clock - clock
					for i := range v.barrels {
						v.barrels[i] -= g.clock - clock
					}
					g.clock = clock
					rested := gunStrokes(t, g, dst, tank, "long after the shot")
					if len(fresh) != len(rested) || len(fresh) < 2 {
						t.Fatalf("%d parts of a gun just taken, %d long after the shot", len(fresh), len(rested))
					}
					for i := range fresh {
						if !fresh[i].samePlace(rested[i]) {
							t.Errorf("part %d: %+v just taken, %+v long after the shot", i, fresh[i], rested[i])
						}
					}
				})
			}
		}
	}
}

func TestFlashBelongsToTheGunThatShot(t *testing.T) {
	g, tank := predictedGame(t)
	g.assets.sprites = must(loadSprites(testData))
	tank.ID, tank.PlayerID, tank.Weapon = 50, 9, sim.KindCannon
	g.animateTank(tank.ID, tank, sim.Step)
	g.shoot(sim.Event{Type: sim.EventShoot, Kind: sim.KindCannon, ID: tank.ID, Dir: tank.Dir, Pos: tank.Pos})
	flashes := func(gun sim.Kind) (n int) {
		c := &canvas{dst: ebiten.NewImage(8, 8), sprites: g.assets.sprites, watch: func(stroke) { n++ }}
		tank.Weapon = gun
		g.drawFlash(c, tank)
		return n
	}
	if own, other := flashes(sim.KindCannon), flashes(sim.KindGauss); own != 1 || other != 0 {
		t.Errorf("%d flashes of the gun that shot, %d of the one taken after it", own, other)
	}
}
