package client

import (
	"cmp"
	"image"
	"slices"
	"testing"

	"tzod/internal/sim"
)

func walledGame(t testing.TB, rows ...string) *game {
	t.Helper()
	g := &game{assets: silent(), walls: map[uint32]*wall{}, grid: map[[2]int][]uint32{}, wood: map[[2]int]bool{}}
	corners := map[rune]int{'#': 0, 'a': 1, 'b': 2, 'c': 3, 'd': 4}
	for y, row := range rows {
		for x, sign := range row {
			corner, ok := corners[sign]
			if !ok {
				continue
			}
			id := uint32(len(g.walls) + 1)
			g.walls[id] = &wall{kind: sim.KindBrick, pos: cell(x, y), corner: corner}
			g.grid[[2]int{x, y}] = []uint32{id}
		}
	}
	return g
}

func cell(x, y int) sim.Vec2 {
	return sim.Vec2{X: float32(x*block + block/2), Y: float32(y*block + block/2)}
}

func (g *game) reaches(from, to sim.Vec2) bool {
	m := lightMap{edges: g.wallEdges(nil, [2]int{-2, -2}, [2]int{20, 20})}
	way := to.Sub(from)
	m.look(shiner{pos: from}, 400)
	near := slices.MinFunc(m.rays, func(a, b ray) int { return cmp.Compare(a.dir.Sub(way.Norm()).Sqr(), b.dir.Sub(way.Norm()).Sqr()) })
	return near.reach >= way.Len()
}

func TestWallsStopLight(t *testing.T) {
	g := walledGame(t,
		".......",
		"..###..",
		".......",
		"..a.b..",
		"..d.c..",
	)
	for _, x := range []struct {
		name     string
		from, to sim.Vec2
		lit      bool
	}{
		{"open ground", cell(0, 0), cell(6, 0), true},
		{"behind a wall", cell(3, 0), cell(3, 2), false},
		{"the wall itself", cell(3, 0), cell(3, 1), true},
		{"past the end of a wall", cell(1, 0), cell(1, 2), true},
		{"through the joint of blocks", sim.Vec2{X: 96, Y: 10}, sim.Vec2{X: 96, Y: 90}, false},
		{"between corners", cell(3, 2), cell(3, 4), true},
		{"the empty half of a corner", cell(3, 3), cell(2, 3).Add(sim.Vec2{X: 10, Y: 10}), true},
		{"through a corner", cell(3, 3), sim.Vec2{X: 60, Y: 90}, false},
	} {
		if got := g.reaches(x.from, x.to); got != x.lit {
			t.Errorf("%s: lit %v", x.name, got)
		}
	}
}

func TestStraightWallIsOneEdge(t *testing.T) {
	g := walledGame(t, "....", "####", "....")
	if n := len(g.wallEdges(nil, [2]int{-1, -1}, [2]int{5, 5})); n != 4 {
		t.Errorf("a straight wall has %d edges", n)
	}
}

func TestLightInWallMovesToItsSurface(t *testing.T) {
	g := walledGame(t, "......", "..##..", "..##..", "......")
	edges := g.wallEdges(nil, [2]int{-1, -1}, [2]int{8, 8})
	hit := sim.Vec2{X: 80, Y: 34}
	if at, ok := g.outOfWall(hit, edges); !ok || g.insideWall(at) || at.Sub(hit).Len() > 5 {
		t.Errorf("light at %v moves to %v", hit, at)
	}
	free := cell(0, 0)
	if at, ok := g.outOfWall(free, edges); !ok || at != free {
		t.Errorf("light on the floor moves to %v", at)
	}
}

func TestGaussRayLightsItsWay(t *testing.T) {
	g := walledGame(t)
	g.assets.light = softLight
	g.extend(&shot{pos: cell(0, 0), kind: sim.KindGaussRay}, cell(10, 0), 0)
	if n := len(g.effects.glows); n != 5 {
		t.Errorf("%d lights on the way", n)
	}
	for _, x := range g.effects.glows {
		if !x.colorOnly {
			t.Error("the ray opens the map at night")
		}
	}
}

func TestOnlyOwnTankIsSeenUnderWood(t *testing.T) {
	g := walledGame(t)
	g.wood[[2]int{3, 3}] = true
	if !g.underWood(cell(3, 3)) || !g.underWood(cell(3, 3).Add(sim.Vec2{X: 30})) || g.underWood(cell(6, 6)) {
		t.Error("wrong place of the wood")
	}
}

func BenchmarkLight(b *testing.B) {
	g := walledGame(b, "#.#.#.#.#.#.#.#.#.", ".a.b.c.d.#.#.#.#.#", "#.#.#.###.#.#.##.#", "..................", "####.####.####.###",
		"..#...#...#...#..#", "#.#.#.#.#.#.#.#.#.", ".a.b.c.d.#.#.#.#.#", "#.#.#.###.#.#.##.#", "..................", "####.####.####.###")
	m := &lightMap{}
	for b.Loop() {
		m.vertices, m.indices = m.vertices[:0], m.indices[:0]
		l := shiner{cell(7, 5), 260, warmLight, 1}
		m.edges = g.wallEdges(m.edges[:0], blockAt(l.pos.Sub(sim.Vec2{X: 260, Y: 260})), blockAt(l.pos.Add(sim.Vec2{X: 260, Y: 260})))
		for range 4 {
			m.shine(l, whitePixel(), 0.25)
		}
	}
}

func TestWoodGivesAwayEverythingButTanks(t *testing.T) {
	g := walledGame(t, "#...", "....", "..#.", "....")
	g.water, g.bodies = map[[2]int]bool{{1, 3}: true}, map[uint32]sim.BodyState{}
	for y := 1; y < 6; y++ {
		for x := 1; x < 6; x++ {
			g.wood[[2]int{x, y}] = true
		}
	}
	for id, kind := range map[uint32]sim.Kind{100: sim.KindTank, 101: sim.KindTurretCannon, 102: sim.KindCrate} {
		g.bodies[id] = sim.BodyState{ID: id, Kind: kind, Pos: cell(4, 4)}
	}
	g.items = map[uint32]sim.ItemState{
		1: {ID: 1, Kind: sim.KindBooster, Pos: cell(3, 4), Visible: true}, 2: {ID: 2, Kind: sim.KindMine, Pos: cell(4, 3), Visible: true},
		3: {ID: 3, Kind: sim.KindHealth, Pos: cell(2, 4)}, 4: {ID: 4, Kind: sim.KindHealth, Pos: cell(9, 9), Visible: true},
	}
	blocks, turrets, crates, mines, items := g.hiddenThings(image.Pt(320, 320), sim.Vec2{})
	if !slices.Equal(blocks, [][2]int{{2, 2}}) {
		t.Errorf("blocks %v are shown", blocks)
	}
	if pools := g.hiddenWater(image.Pt(320, 320), sim.Vec2{}); !slices.Contains(pools, [2]int{1, 3}) {
		t.Errorf("water %v is shown", pools)
	}
	if len(mines) != 1 || mines[0].ID != 2 {
		t.Errorf("mines %v are shown", mines)
	}
	if len(items) != 1 || items[0].ID != 1 {
		t.Errorf("items %v are shown", items)
	}
	if len(crates) != 1 || crates[0].ID != 102 {
		t.Errorf("crates %v are shown", crates)
	}
	if len(turrets) != 1 || turrets[0].ID != 101 {
		t.Errorf("bodies %v are shown", turrets)
	}
}

func TestEdgesOfWoodGiveAwayWalls(t *testing.T) {
	g := walledGame(t, "....", ".###", ".###", ".###")
	clear(g.wood)
	g.right, g.bottom = 320, 320
	g.wood[[2]int{2, 2}] = true
	g.water = map[[2]int]bool{}
	blocks, _, _, _, _ := g.hiddenThings(image.Pt(320, 320), sim.Vec2{})
	for at := range g.underLeaves([2]int{}, [2]int{9, 9}) {
		if hidden := len(g.grid[at]) > 0; hidden != slices.Contains(blocks, at) {
			t.Errorf("%v is hidden: %v, shown in %v", at, hidden, blocks)
		}
	}
	if len(blocks) != 9 {
		t.Errorf("only %v are shown", blocks)
	}
}

func TestWaterUnderLeavesHasItsShores(t *testing.T) {
	g := walledGame(t)
	clear(g.wood)
	g.right, g.bottom = 320, 320
	g.water = map[[2]int]bool{}
	for x := 2; x < 8; x++ {
		g.water[[2]int{x, 4}] = true
		for y := 1; y < 8; y++ {
			g.wood[[2]int{x, y}] = true
		}
	}
	pools := g.hiddenWater(image.Pt(320, 320), sim.Vec2{})
	for at := range g.underLeaves([2]int{}, [2]int{9, 9}) {
		wet := g.water[at]
		g.shore(at, func(int) { wet = true })
		if wet && !slices.Contains(pools, at) {
			t.Errorf("the water at %v is cut off", at)
		}
	}
	if !slices.Contains(pools, [2]int{4, 3}) || !slices.Contains(pools, [2]int{4, 5}) {
		t.Errorf("no shores in %v", pools)
	}
}

func TestThingsAreDrawnInOneOrder(t *testing.T) {
	g := walledGame(t)
	g.items, g.bodies, g.water = map[uint32]sim.ItemState{}, map[uint32]sim.BodyState{}, map[[2]int]bool{}
	g.wood[[2]int{2, 2}] = true
	for id := range uint32(40) {
		g.items[id] = sim.ItemState{ID: id, Kind: sim.KindMine, Pos: cell(2, 2), Visible: true}
		g.bodies[id] = sim.BodyState{ID: id, Kind: sim.KindCrate, Pos: cell(2, 2)}
	}
	for range 5 {
		_, _, crates, mines, _ := g.hiddenThings(image.Pt(320, 320), sim.Vec2{})
		if !slices.IsSortedFunc(mines, func(a, b sim.ItemState) int { return cmp.Compare(a.ID, b.ID) }) {
			t.Fatal("mines change their order")
		}
		if !slices.IsSortedFunc(crates, func(a, b sim.BodyState) int { return cmp.Compare(a.ID, b.ID) }) {
			t.Fatal("crates change their order")
		}
	}
}
