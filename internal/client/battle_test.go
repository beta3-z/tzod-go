package client

import (
	"crypto/sha256"
	"fmt"
	"io/fs"
	"slices"
	"testing"

	"github.com/hajimehoshi/ebiten/v2"

	"tzod/internal/mapfile"
	"tzod/internal/protocol"
	"tzod/internal/sim"
)

func (g *game) brokenNumber() string {
	vec := func(list ...sim.Vec2) bool {
		for _, p := range list {
			if !finite(p.X, p.Y) {
				return false
			}
		}
		return true
	}
	for _, p := range g.effects.particles {
		if !vec(p.pos, p.vel, p.dir) || !finite(p.size, p.grow, p.life, p.age) {
			return fmt.Sprintf("particle %+v", p)
		}
	}
	for _, m := range g.effects.marks {
		if !vec(m.pos, m.dir) || !finite(m.life, m.widen, m.faint) {
			return fmt.Sprintf("mark %+v", m)
		}
	}
	for _, l := range g.effects.glows {
		if !vec(l.pos, l.to) || !finite(l.radius, l.intensity, l.life) {
			return fmt.Sprintf("glow %+v", l)
		}
	}
	for _, d := range g.drops {
		if !vec(d.pos, d.vel) || !finite(d.height, d.rise, d.size) {
			return fmt.Sprintf("drop %+v", d)
		}
	}
	for _, v := range g.assets.lightMap.vertices {
		if !finite(v.DstX, v.DstY, v.ColorR, v.ColorG, v.ColorB) {
			return fmt.Sprintf("light %+v", v)
		}
	}
	for _, level := range g.pool.level {
		if !finite(level) {
			return "the height of water"
		}
	}
	if !vec(g.camera, g.ahead.shift) {
		return "the camera"
	}
	return ""
}

func TestWholeBattleIsDrawnWithNumbers(t *testing.T) {
	const name, seconds, everyFrame = "new_poligon", 25, 12
	classic := must(loadSprites(testData))
	data := must(fs.ReadFile(testData, "maps/"+name+".tzod"))
	for _, theme := range themes {
		t.Run(theme.name, func(t *testing.T) {
			t.Parallel()
			w := must(sim.NewWorld(must(mapfile.Parse(data)), 4))
			me := w.AddPlayer("tester", sim.DefaultTankClass, "blue", 0)
			players := []protocol.Player{{ID: me.ID, Nick: "tester", Skin: "blue"}}
			for range 7 {
				p := w.AddBot("bot", sim.DefaultTankClass, "red", 0, sim.Hard)
				players = append(players, protocol.Player{ID: p.ID, Nick: "bot", Skin: "red", Bot: true})
			}
			a := silent()
			a.sprites, a.light = must(loadTheme(testData, classic, theme.name)), softLight
			g := must(newGame(a, &protocol.Welcome{PlayerID: me.ID, TickRate: sim.TickRate, Map: name, MapHash: sha256.Sum256(data)}, 0))
			g.setPlayers(players)
			screen := ebiten.NewImage(1024, viewHeight)
			strokes := 0
			g.watch = func(s stroke) {
				if strokes++; !s.finite() {
					t.Fatalf("%.2f s: a thing is drawn at %+v", g.clock, s)
				}
			}
			seen := map[string]bool{}
			for tick := range seconds * sim.TickRate {
				w.SetControl(me, sim.Control{Gas: 1, Steering: sim.Direction(float32(tick/90) * 1.7), Attack: tick%200 < 120, Pickup: true})
				w.Step()
				if tank := me.Tank(); tank != nil && tick%150 == 60 {
					for _, class := range []string{"weap_plazma", "pu_shield", "pu_booster"} {
						if err := w.Equip(tank, must(w.Create(class, tank.Pos)).(*sim.Pickup)); err != nil {
							t.Fatal(err)
						}
					}
				}
				if tick%2 == 0 {
					s := &protocol.Snapshot{Tick: w.Tick(), Events: w.TakeEvents(), Removed: w.TakeRemoved()}
					for _, b := range slices.Concat(w.Movable(), w.Turrets(), w.TakeTouched()) {
						s.Bodies = append(s.Bodies, w.State(b))
					}
					for _, p := range w.Pickups() {
						s.Items = append(s.Items, p.State())
					}
					for _, p := range w.Projectiles() {
						s.Projectiles = append(s.Projectiles, protocol.Projectile{
							ID: p.ID, Owner: p.OwnerID(), Serial: p.Serial(), Kind: p.Kind, Boosted: p.Boosted,
							Pos: p.Pos, Velocity: p.Dir.Mul(p.Speed), KindState: p.KindState(),
						})
					}
					g.receive(s)
				}
				g.control(sim.Control{})
				g.step()
				for _, s := range g.bodies {
					seen["turret"] = seen["turret"] || s.Kind.IsTurret()
					seen["shield"] = seen["shield"] || s.Flags&sim.FlagShield != 0
					seen["booster"] = seen["booster"] || s.Flags&sim.FlagBooster != 0
					seen["weapon"] = seen["weapon"] || s.Kind == sim.KindTank && s.Weapon != 0
				}
				seen["item"] = seen["item"] || len(g.items) > 0
				seen["effect"] = seen["effect"] || len(g.effects.particles) > 50
				seen["lamp"] = seen["lamp"] || len(a.lightMap.vertices) > 0
				seen["water"] = seen["water"] || a.waves.any || !g.has("water_wet")
				if tick%everyFrame == 0 {
					g.draw(screen)
				}
				if broken := g.brokenNumber(); broken != "" {
					t.Fatalf("%.2f s: %s", g.clock, broken)
				}
			}
			for _, what := range []string{"turret", "shield", "booster", "weapon", "item", "effect", "lamp", "water"} {
				if !seen[what] {
					t.Errorf("the battle has no %s", what)
				}
			}
			if strokes < 10000 {
				t.Errorf("only %d things are drawn", strokes)
			}
			t.Logf("%d things are drawn", strokes)
		})
	}
}
