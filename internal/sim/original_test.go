package sim

import (
	"bufio"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"tzod/internal/mapfile"
)

func loadWorld(t testing.TB, name string) *World {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("../../data/maps", name+".tzod"))
	if err != nil {
		t.Fatal(err)
	}
	m, err := mapfile.Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	w, err := NewWorld(m, 1)
	if err != nil {
		t.Fatal(err)
	}
	return w
}

// putTank places a tank that does not respawn.
func putTank(w *World, class string, pos, dir Vec2) *Body {
	b := newTank(&Player{ID: w.newID(), Class: class, left: true}, w.class(class), pos)
	b.ID, b.Dir = w.newID(), dir
	w.add(b)
	return b
}

// keepOnly removes other objects, they were not in the world when the records
// were made.
func keepOnly(w *World, kinds ...Kind) {
	for _, b := range w.bodies {
		if !slices.Contains(kinds, b.Kind) {
			w.remove(b, false, nil)
		}
	}
	for _, p := range w.pickups {
		w.killPickup(p)
	}
	w.triggers = nil
	w.dropGone()
}

// TestMatchesOriginal replays trajectories recorded from the C++ physics.
// File names are "map,tanks,seed,class.txt". Collisions amplify rounding
// errors: even the original built with other compiler flags drifts away from
// itself in several hundred ticks, so the records are short.
func TestMatchesOriginal(t *testing.T) {
	files, _ := filepath.Glob("testdata/original/*.txt")
	if len(files) == 0 {
		t.Fatal("no records")
	}
	for _, file := range files {
		name := strings.TrimSuffix(filepath.Base(file), ".txt")
		t.Run(name, func(t *testing.T) {
			f, err := os.Open(file)
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()

			parts := strings.Split(name, ",")
			count, _ := strconv.Atoi(parts[1])
			seed, _ := strconv.Atoi(parts[2])
			w := loadWorld(t, parts[0])
			keepOnly(w, KindBrick, KindConcrete, KindWater, KindCrate)

			var tanks []*Body
			for i := range min(count, len(w.spawns)) {
				s := w.spawns[len(w.spawns)-1-i]
				tanks = append(tanks, putTank(w, parts[3], s.Pos, s.Dir))
			}

			input := &World{seed: uint32(seed)}
			lines := bufio.NewScanner(f)
			firstBad := 0
			for lines.Scan() {
				var tick, n int
				var pos, dir, lv Vec2
				var av, health float32
				if _, err := fmt.Sscan(lines.Text(), &tick, &n, &pos.X, &pos.Y, &dir.X, &dir.Y, &lv.X, &lv.Y, &av, &health); err != nil {
					t.Fatal(err)
				}
				for int(w.tick) < tick {
					if w.tick%30 == 0 {
						for _, b := range tanks {
							a := float32(input.random()) / 65536 * twoPi
							b.tank.control = Control{Steering: Direction(a), Gas: 1}
							if input.random()%4 == 0 {
								b.tank.control.Gas = -1
							}
						}
					}
					w.Step()
				}
				b := tanks[n]
				diff := max(b.Pos.Sub(pos).Len(), float32(math.Abs(float64(b.Health-health))))
				if firstBad == 0 && (b.dead || diff > 0.5) {
					firstBad = tick
					t.Logf("tick %d tank %d: off by %.3f, health %.1f want %.1f", tick, n, diff, b.Health, health)
				}
			}
			if firstBad != 0 {
				t.Errorf("diverged at tick %d", firstBad)
			}
		})
	}
}

// TestCollisionsMatchOriginal compares single collisions with the C++ code.
func TestCollisionsMatchOriginal(t *testing.T) {
	f, err := os.Open("testdata/collisions.txt")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	hits := 0
	for lines := bufio.NewScanner(f); lines.Scan(); {
		var corner, hit int
		var pos Vec2
		var angle float32
		var want overlap
		if _, err := fmt.Sscan(lines.Text(), &corner, &pos.X, &pos.Y, &angle, &hit,
			&want.point.X, &want.point.Y, &want.normal.X, &want.normal.Y, &want.depth); err != nil {
			t.Fatal(err)
		}
		wall := newBody(KindBrick, Vec2{112, 112})
		wall.Corner = corner
		got, ok := wall.intersectRect(Vec2{18.75, 18.5}, pos, Direction(angle))
		if ok != (hit == 1) || got.point.Sub(want.point).Len() > 0.01 ||
			got.normal.Sub(want.normal).Len() > 1e-3 || abs(got.depth-want.depth) > 1e-3 {
			t.Errorf("%s: got %v %+v", lines.Text(), ok, got)
		}
		hits += hit
	}
	if hits < 500 {
		t.Fatalf("only %d hits recorded", hits)
	}
}

// TestMatchLikeOriginal replays whole matches with weapons, items, turrets and
// bots. File names are "map,players,bot,seed.txt". The random generator is used
// by almost all the logic, so its state differs as soon as anything does. The
// records end before rounding errors in collisions become visible.
func TestMatchLikeOriginal(t *testing.T) {
	files, _ := filepath.Glob("testdata/match/*.txt")
	if len(files) == 0 {
		t.Fatal("no records")
	}
	for _, file := range files {
		name := strings.TrimSuffix(filepath.Base(file), ".txt")
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			data, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			parts := strings.Split(name, ",")
			count, _ := strconv.Atoi(parts[1])
			difficulty, _ := strconv.Atoi(parts[2])
			seed, _ := strconv.Atoi(parts[3])
			w := loadWorld(t, parts[0])
			w.seed = uint32(seed)

			input := &World{seed: uint32(seed)}
			controls := make([]Control, count)
			angle := func() float32 { return float32(input.random()) / 65536 * twoPi }
			for tick, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
				if tick%7 == 0 && len(w.players) < count {
					if difficulty > 0 && tick == 0 {
						w.AddBot("", "", "", 0, Difficulty(difficulty))
					} else {
						w.AddPlayer("", "", "", 0)
					}
				}
				if tick%30 == 0 {
					for i := range controls {
						c := &controls[i]
						c.Steering, c.Gas = Direction(angle()), 1
						if input.random()%4 == 0 {
							c.Gas = -1
						}
						c.WeaponAngle = angle()
						c.RotateWeapon = input.random()%4 != 0
						c.Attack = input.random()%4 != 0
						c.Pickup = input.random()%4 == 0
					}
				}
				for i, p := range w.players {
					w.SetControl(p, controls[i])
				}
				w.Step()

				fields := strings.Fields(line)
				got := fmt.Sprintf("%d %d", tick+1, w.seed)
				same := fields[1] == strconv.FormatUint(uint64(w.seed), 10)
				for i, p := range w.players {
					want := fields[2+4*i : 6+4*i]
					if p.tank == nil {
						got += " 0 0 0 dead"
						same = same && want[3] == "dead"
						continue
					}
					b, gun := p.tank, "-"
					if b.tank.weapon != nil {
						gun = b.tank.weapon.Kind.Class()
					}
					got += fmt.Sprintf(" %v %v %v %s", b.Pos.X, b.Pos.Y, b.Health, gun)
					same = same && want[3] == gun && near(want[0], b.Pos.X) && near(want[1], b.Pos.Y) && near(want[2], b.Health)
				}
				if !same {
					t.Fatalf("different result:\n got %s\nwant %s", got, line)
				}
			}
		})
	}
}

// TestRangeLikeOriginal shoots from every weapon, with and without a booster,
// and lets every turret shoot. File names are "class,boosted,seed.txt".
func TestRangeLikeOriginal(t *testing.T) {
	files, _ := filepath.Glob("testdata/range/*.txt")
	if len(files) != 24 { // 10 weapons twice and 4 turrets
		t.Fatalf("%d records", len(files))
	}
	for _, file := range files {
		name := strings.TrimSuffix(filepath.Base(file), ".txt")
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			data, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			parts := strings.Split(name, ",")
			kind := KindByClass(parts[0])
			seed, _ := strconv.Atoi(parts[2])
			w := emptyWorldSize(t, 32)
			w.seed = uint32(seed)
			w.spawns = []*SpawnPoint{{Pos: Vec2{208, 528}, Dir: Vec2{1, 0}}, {Pos: Vec2{720, 528}, Dir: Vec2{1, 0}}}
			for i := range 12 {
				if i != 5 && i != 6 {
					put(w, []Kind{KindConcrete, KindBrick}[i%2], Vec2{496, float32(336 + i*32)})
				}
			}
			for i := range 4 {
				put(w, KindCrate, Vec2{600, float32(400 + i*70)}).Health = 30
			}
			for i := range 10 {
				put(w, KindBrick, Vec2{880, float32(368 + i*32)})
			}
			if kind.IsTurret() {
				b := newTurret(kind, Vec2{480, 720}, 0)
				b.ID = w.newID()
				w.add(b)
			}
			var players []*Player
			for range 2 {
				players = append(players, w.AddPlayer("", "", "", 0))
				run(w, 7)
			}

			armed := false
			for n, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
				i := n + 14
				if b := players[0].tank; b != nil && !armed && kind.IsWeapon() {
					armed = true
					w.attach(w.addPickup(w.newPickup(w.newID(), kind, b.Pos)), b)
					if parts[1] == "1" {
						w.attach(w.addPickup(w.newPickup(w.newID(), KindBooster, b.Pos)), b)
					}
				}
				shooter := Control{
					Attack: i%200 < 150, RotateWeapon: true, Steering: Vec2{1, 0},
					WeaponAngle: 0.25*float32(i/40%5) - 0.5,
				}
				target := Control{Steering: Vec2{0, -1}}
				if i/120%2 == 1 {
					target.Steering.Y = 1
				}
				if i/60%3 != 0 {
					target.Gas = 0.6
				}
				w.SetControl(players[0], shooter)
				w.SetControl(players[1], target)
				w.Step()

				fields := strings.Fields(line)
				same := fields[1] == strconv.FormatUint(uint64(w.seed), 10)
				got := fmt.Sprintf("%d %d", i+1, w.seed)
				for k, p := range players {
					want := fields[2+4*k:]
					if p.tank == nil {
						got += " 0 0 0 dead"
						same = same && want[3] == "dead"
						continue
					}
					got += fmt.Sprintf(" %v %v %v", p.tank.Pos.X, p.tank.Pos.Y, p.tank.Health)
					same = same && near(want[0], p.tank.Pos.X) && near(want[1], p.tank.Pos.Y) && near(want[2], p.tank.Health)
				}
				walls, health := 0, float32(0)
				for _, b := range w.bodies {
					if b.tank == nil {
						walls++
						health += b.Health
					}
				}
				got += fmt.Sprintf(" %d %v", walls, health)
				if !same || fields[10] != strconv.Itoa(walls) || !nearBy(fields[11], health, 2) {
					t.Fatalf("different result:\n got %s\nwant %s", got, line)
				}
			}
		})
	}
}

func near(want string, got float32) bool { return nearBy(want, got, 0.5) }

func nearBy(want string, got, tolerance float32) bool {
	x, err := strconv.ParseFloat(want, 32)
	return err == nil && abs(float32(x)-got) < tolerance
}
