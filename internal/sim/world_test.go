package sim

import (
	"math"
	"math/rand/v2"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"tzod/internal/mapfile"
)

func emptyWorld(t testing.TB) *World { return emptyWorldSize(t, 64) }

func emptyWorldSize(t testing.TB, blocks int32) *World {
	t.Helper()
	w, err := NewWorld(&mapfile.Map{Attrs: map[string]mapfile.Value{
		"width":  {Type: mapfile.TypeInt, Int: blocks},
		"height": {Type: mapfile.TypeInt, Int: blocks},
	}}, 1)
	if err != nil {
		t.Fatal(err)
	}
	return w
}

func put(w *World, kind Kind, pos Vec2) *Body {
	b := newBody(kind, pos)
	b.ID, b.Health, b.HealthMax = w.newID(), 50, 50
	if kind == KindCrate {
		b.dyn = &dynamics{invMass: 5, invInertia: 5.0 * 3.0 / (16*16 + 16*16), percussion: 1, fragility: 1, dryX: 400, dryY: 400, dryW: 40}
	}
	w.add(b)
	return b
}

func run(w *World, ticks int) {
	for range ticks {
		w.Step()
	}
}

func TestTankReachesClassSpeed(t *testing.T) {
	for class, c := range tankClasses {
		w := emptyWorld(t)
		b := putTank(w, class, Vec2{100, 1000}, Vec2{1, 0})
		b.tank.control.Gas = 1
		run(w, 5*TickRate)
		if v := b.dyn.lv.Len(); abs(v-c.maxSpeed) > c.maxSpeed*0.02 {
			t.Errorf("%s: speed %v, want about %v", class, v, c.maxSpeed)
		}
		b.tank.control.Gas = 0
		run(w, 2*TickRate)
		if v := b.dyn.lv.Len(); v != 0 {
			t.Errorf("%s: still moves at %v after braking", class, v)
		}
	}
}

func TestTankTurnsToSteering(t *testing.T) {
	w := emptyWorld(t)
	b := putTank(w, "default", Vec2{1000, 1000}, Vec2{1, 0})
	want := Direction(2)
	b.tank.control.Steering = want
	run(w, 3*TickRate)
	if b.Dir.Dot(want) < 0.99 {
		t.Errorf("direction %v, want %v", b.Dir, want)
	}
}

func TestWallsStopTank(t *testing.T) {
	for _, kind := range []Kind{KindConcrete, KindWater} {
		w := emptyWorld(t)
		for y := range 10 {
			put(w, kind, Vec2{1008, float32(850 + y*BlockSize)})
		}
		b := putTank(w, "default", Vec2{700, 1000}, Vec2{1, 0})
		b.tank.control.Gas = 1
		before := w.BodyCount()
		for range 10 * TickRate {
			w.Step()
			if b.dead {
				break
			}
			if b.Pos.X > 1008-BlockSize/2 {
				t.Fatalf("kind %d: tank went through the wall to %v", kind, b.Pos)
			}
		}
		if b.Health >= 100 {
			t.Errorf("kind %d: the crash did no damage", kind)
		}
		if w.BodyCount() < before-1 {
			t.Errorf("kind %d: indestructible wall was destroyed", kind)
		}
	}
}

func TestRammingBreaksBrick(t *testing.T) {
	w := emptyWorld(t)
	brick := put(w, KindBrick, Vec2{1000, 1000})
	b := putTank(w, "heavy", Vec2{700, 1000}, Vec2{1, 0})
	b.tank.control.Gas = 1
	run(w, 20*TickRate)
	if !brick.dead {
		t.Fatalf("brick survived with health %v", brick.Health)
	}
	removed := w.TakeRemoved()
	if len(removed) == 0 || removed[0].ID != brick.ID || !removed[0].Destroyed || removed[0].By != b.Player().ID {
		t.Errorf("wrong removal event: %+v", removed)
	}
	if len(w.TakeRemoved()) != 0 {
		t.Error("removal is reported twice")
	}
}

func TestTankPushesCrate(t *testing.T) {
	w := emptyWorld(t)
	crate := put(w, KindCrate, Vec2{800, 1000})
	b := putTank(w, "default", Vec2{740, 1000}, Vec2{1, 0})
	b.tank.control.Gas = 0.3
	run(w, TickRate)
	if crate.Pos.X < 810 {
		t.Errorf("crate did not move: %v", crate.Pos)
	}
}

func TestLeavingMapDestroysTank(t *testing.T) {
	w := emptyWorld(t)
	b := putTank(w, "default", Vec2{60, 1000}, Vec2{-1, 0})
	b.tank.control.Gas = 1
	run(w, 2*TickRate)
	if !b.dead {
		t.Errorf("tank is alive outside of the map at %v", b.Pos)
	}
}

func TestRespawn(t *testing.T) {
	const wait = respawnDelay*TickRate + 1
	w := loadWorld(t, "dm1")
	p := w.AddPlayer("a", "default", "", 0)
	run(w, wait-5)
	if p.Tank() != nil {
		t.Fatal("tank appeared too early")
	}
	run(w, 5)
	first := p.Tank()
	if first == nil {
		t.Fatal("tank did not appear")
	}
	w.destroy(first, nil)
	w.dropGone()
	if p.Tank() != nil || p.Deaths != 1 {
		t.Fatalf("tank %v, deaths %d after destruction", p.Tank(), p.Deaths)
	}
	run(w, wait)
	if p.Tank() == nil || p.Tank() == first {
		t.Fatal("no new tank after respawn delay")
	}
	w.RemovePlayer(p)
	if len(w.Movable()) != 0 || len(w.Players()) != 0 {
		t.Error("player left something behind")
	}
}

func TestTeamMapsSplitPlayers(t *testing.T) {
	w := loadWorld(t, "Two Fortresses")
	teams := map[int]int{}
	for range 4 {
		p := w.AddPlayer("a", "default", "", 0)
		teams[p.Team]++
	}
	if len(teams) != 2 || teams[0] != 0 {
		t.Fatalf("players per team: %v, want two equal teams", teams)
	}
	for team, n := range teams {
		if n != 2 {
			t.Errorf("team %d has %d players", team, n)
		}
	}
	run(w, respawnDelay*TickRate+1)
	for _, p := range w.Players() {
		if p.Tank() == nil {
			t.Errorf("player of team %d did not appear", p.Team)
		}
	}
}

func TestUnknownClassAndBadControl(t *testing.T) {
	w := loadWorld(t, "dm1")
	p := w.AddPlayer("a", "no such class", "", 99)
	run(w, respawnDelay*TickRate+1)
	nan, inf := float32(math.NaN()), float32(math.Inf(1))
	for _, c := range []Control{
		{Steering: Vec2{nan, 1}, Gas: nan, WeaponAngle: nan, RotateWeapon: true},
		{Steering: Vec2{inf, -inf}, Gas: inf, WeaponAngle: inf},
		{Steering: Vec2{1e30, 1e30}, Gas: 1e30},
	} {
		w.SetControl(p, c)
		run(w, 10)
	}
	b := p.Tank()
	if b == nil || !b.Pos.finite() || !b.dyn.lv.finite() || b.dyn.lv.Len() > 300 {
		t.Errorf("control broke the tank: %+v", b)
	}
}

func polygon(b *Body) []Vec2 {
	var out []Vec2
	for _, v := range rectVertices(Vec2{b.halfLength, b.halfWidth}, b.Dir) {
		out = append(out, b.Pos.Add(v))
	}
	return out
}

// polygonsDepth is a textbook separating axis test: the smallest overlap of
// projections over all edge normals, negative when polygons are apart.
func polygonsDepth(a, b []Vec2) float32 {
	depth := float32(math.MaxFloat32)
	center := func(p []Vec2) (c Vec2) {
		for _, v := range p {
			c = c.Add(v.Mul(1 / float32(len(p))))
		}
		return c
	}
	for _, p := range [][]Vec2{a, b} {
		// Sort vertices by angle, so that neighbors make edges.
		p, c := slices.Clone(p), center(p)
		slices.SortFunc(p, func(u, v Vec2) int {
			return int(sign(u.Sub(c).Angle() - v.Sub(c).Angle()))
		})
		for i := range p {
			n := p[(i+1)%len(p)].Sub(p[i]).Perp().Norm()
			minA, maxA := project(a, n)
			minB, maxB := project(b, n)
			depth = min(depth, maxA-minB, maxB-minA)
		}
	}
	return depth
}

func project(p []Vec2, n Vec2) (lo, hi float32) {
	lo, hi = math.MaxFloat32, -math.MaxFloat32
	for _, v := range p {
		lo, hi = min(lo, v.Dot(n)), max(hi, v.Dot(n))
	}
	return lo, hi
}

// Only whole walls: for cut ones the original uses an approximation, which is
// covered by TestCollisionsMatchOriginal.
func TestIntersectRectAgainstPolygons(t *testing.T) {
	rnd := rand.New(rand.NewPCG(1, 2))
	hits := 0
	for range 200_000 {
		wall := newBody(KindBrick, Vec2{100, 100})
		other := newBody(KindTank, Vec2{60 + rnd.Float32()*80, 60 + rnd.Float32()*80})
		other.halfLength, other.halfWidth = 37.5/2, 18.5
		other.Dir = Direction(rnd.Float32() * twoPi)

		o, hit := wall.intersectRect(Vec2{other.halfLength, other.halfWidth}, other.Pos, other.Dir)
		want := polygonsDepth(polygon(wall), polygon(other))
		if abs(want) < 0.01 {
			continue // touching, rounding decides
		}
		if hit != (want > 0) {
			t.Fatalf("rect at %v dir %v: hit %v, true depth %v", other.Pos, other.Dir, hit, want)
		}
		if !hit {
			continue
		}
		hits++
		if abs(o.depth-want) > 0.01 {
			t.Fatalf("rect at %v dir %v: depth %v, want %v", other.Pos, other.Dir, o.depth, want)
		}
		if abs(o.normal.Len()-1) > 1e-4 || !o.point.finite() {
			t.Fatalf("bad overlap %+v", o)
		}
	}
	if hits < 10_000 {
		t.Fatalf("only %d hits, the test checks nothing", hits)
	}
}

func allMaps(t testing.TB) []string {
	files, err := filepath.Glob("../../data/maps/*.tzod")
	if err != nil || len(files) == 0 {
		t.Fatal("no maps")
	}
	for i, f := range files {
		files[i] = strings.TrimSuffix(filepath.Base(f), ".tzod")
	}
	return files
}

// TestAllMapsSurviveChaos drives tanks randomly over every map.
func TestAllMapsSurviveChaos(t *testing.T) {
	for _, name := range allMaps(t) {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			play := func() ([]Vec2, int) {
				w := loadWorld(t, name)
				rnd := rand.New(rand.NewPCG(3, 4))
				for range 8 {
					w.AddPlayer("p", "default", "", 0)
				}
				spawned := false
				for tick := range 15 * TickRate {
					for _, p := range w.Players() {
						if tick%20 == 0 {
							w.SetControl(p, Control{Steering: Direction(rnd.Float32() * twoPi), Gas: rnd.Float32()*3 - 1})
						}
						spawned = spawned || p.Tank() != nil
					}
					w.Step()
					for _, b := range w.Movable() {
						if !b.Pos.finite() || !b.dyn.lv.finite() || !finite(b.dyn.av) || abs(b.Dir.Sqr()-1) > 1e-3 {
							t.Fatalf("tick %d: broken body %+v %+v", tick, b, b.dyn)
						}
						if w.Body(b.ID) != b || !slices.Contains(w.cells[b.cell], b) {
							t.Fatalf("tick %d: body %d is lost", tick, b.ID)
						}
					}
				}
				if !spawned {
					t.Error("nobody could spawn")
				}
				var end []Vec2
				for _, b := range w.Movable() {
					end = append(end, b.Pos)
				}
				return end, w.BodyCount()
			}
			pos1, n1 := play()
			pos2, n2 := play()
			if n1 != n2 || !slices.Equal(pos1, pos2) {
				t.Error("the same match gave different results")
			}
		})
	}
}

func BenchmarkStep(b *testing.B) {
	w := loadWorld(b, "DM-DANGEROUS CITY")
	for range 16 {
		w.AddPlayer("p", "default", "", 0)
	}
	run(w, respawnDelay*TickRate+1)
	rnd := rand.New(rand.NewPCG(3, 4))
	for b.Loop() {
		for _, p := range w.Players() {
			w.SetControl(p, Control{Steering: Direction(rnd.Float32() * twoPi), Gas: 1})
		}
		w.Step()
	}
}
