package client

import (
	"math"
	"strings"

	"tzod/internal/protocol"
	"tzod/internal/sim"
)

const titleLetters = `
..###.◢#◣.#.#.###..
...◢#.#.#.#◣#.#....
..◢#◤.#.#.###.##...
..#◤..#.#.#◥#.#....
..###.◥#◤.#.#.###..
...................
......◢#◣.###......
......#.#.##.......
......◥#◤.#........
...................
##◣.###.◢#◣.###.#.#
#.#.#...#.#..#..#.#
#.#.##..###..#..###
#.#.#...#.#..#..#.#
##◤.###.#.#..#..#.#
`

const (
	titleWide, titleHigh = 96, 40
	titleLeft, titleTop  = 44, 13
	titleCells           = 19
	titleMenu            = 392
	titleHero, titleFoe  = 1, 2
)

var titleShapes = map[rune]int{'#': 0, '◤': 1, '◥': 2, '◢': 3, '◣': 4}

type spot struct{ x, y, r float32 }

var (
	titleWoods = []spot{
		{-9, -4, 4.5}, {-14, 1, 3.5}, {-12, 13, 4}, {-4, 17, 3}, {-20, 8, 5}, {-30, -2, 6}, {-34, 14, 6},
		{17.5, -5, 3}, {22, -2, 3.6}, {24, 4, 3}, {23, 14, 3.4}, {30, 8, 4}, {36, -3, 6}, {40, 14, 6},
	}
	titleLakes = []spot{{6, 18.5, 2.2}, {9, 19, 2.6}, {12, 18.6, 1.8}, {30, 0, 3}, {-24, 2, 3}}
	titleRuins = []spot{{0.5, 7, 0}, {0.5, 8, 0}, {1.5, 8, 0}}
	titleBoxes = []spot{{15.1, 7.9, 0.2}, {14, 8.1, -0.4}, {0.3, 2.4, 0.1}}
)

type title struct {
	*game
}

func cellAt(x, y float32) sim.Vec2 {
	return sim.Vec2{X: (titleLeft + x + 0.5) * block, Y: (titleTop + y + 0.5) * block}
}

func newTitle(a *assets) *title {
	g := &game{
		assets: a, welcome: &protocol.Welcome{}, shown: &protocol.Snapshot{}, quiet: true,
		walls: map[uint32]*wall{}, grid: map[[2]int][]uint32{}, water: map[[2]int]bool{}, wood: map[[2]int]bool{},
		items: map[uint32]sim.ItemState{}, bodies: map[uint32]sim.BodyState{}, tanks: map[uint32]*tankView{}, players: map[uint32]protocol.Player{},
		right: titleWide * block, bottom: titleHigh * block,
	}
	id := uint32(titleFoe)
	wall := func(kind sim.Kind, pos sim.Vec2, corner int, health float32) {
		id++
		g.setWall(sim.BodyState{ID: id, Kind: kind, Pos: pos, Corner: uint8(corner), Health: health, HealthMax: 1}, "")
	}
	for y, line := range strings.Split(strings.Trim(titleLetters, "\n"), "\n") {
		for x, r := range []rune(line) {
			if corner, solid := titleShapes[r]; solid {
				wall(sim.KindConcrete, cellAt(float32(x), float32(y)), corner, 1)
			}
		}
	}
	for i, s := range titleRuins {
		wall(sim.KindBrick, middleOf(blockAt(cellAt(s.x, s.y))), 0, 1-0.3*float32(i%3))
	}
	for y := range titleHigh {
		for x := range titleWide {
			at := [2]int{x, y}
			switch {
			case covers(titleLakes, at, 0):
				wall(sim.KindWater, middleOf(at), 0, 1)
			case covers(titleWoods, at, 1.2):
				g.wood[at] = true
			}
		}
	}
	for _, s := range titleBoxes {
		id++
		g.bodies[id] = sim.BodyState{ID: id, Kind: sim.KindCrate, Pos: cellAt(s.x, s.y), Dir: sim.Direction(s.r), Health: 1, HealthMax: 1}
	}
	g.bodies[titleHero] = sim.BodyState{ID: titleHero, PlayerID: titleHero, Kind: sim.KindTank, Dir: sim.Vec2{X: -1}, Weapon: sim.KindCannon, Health: 1, HealthMax: 1}
	g.bodies[titleFoe] = sim.BodyState{
		ID: titleFoe, PlayerID: titleFoe, Kind: sim.KindTank, Pos: cellAt(3.7, 7), Dir: sim.Direction(0.5), Aim: 0.7, Health: 0.15, HealthMax: 1,
	}
	g.players[titleFoe] = protocol.Player{ID: titleFoe, Skin: "red"}
	for who := range uint32(titleFoe) {
		g.tanks[who+1] = &tankView{shotAt: math.Inf(-1), barrels: barrelsAtRest, wear: wear{turn: 1}}
	}
	g.tanks[titleFoe].wear.follow(g.bodies[titleFoe], nil)
	return &title{game: g}
}

func covers(list []spot, at [2]int, rough float32) bool {
	x, y := float32(at[0]-titleLeft), float32(at[1]-titleTop)
	for _, s := range list {
		r := s.r - rough*float32(scatter(at[0], at[1])%100)/100
		if (x-s.x)*(x-s.x)+(y-s.y)*(y-s.y) < r*r {
			return true
		}
	}
	return false
}

func (t *title) aim(width float32) {
	const letters = titleCells * block
	left := max(titleMenu, (titleMenu-16+width-letters)/2)
	t.camera = sim.Vec2{X: titleLeft*block - left + width/2, Y: (titleTop + 7.5) * block}
}

func heroWay(at float64) sim.Vec2 {
	const drive, way = 2.6, 300
	left := 1 - min(1, at/drive)
	return cellAt(17.2, 6.6).Add(sim.Vec2{X: float32(way * left * left)})
}

func (t *title) step(skin string, x, y float32, width, height int) {
	const dt = sim.Step
	t.aim(float32(width))
	t.clock += dt
	t.time = t.clock
	t.players[titleHero] = protocol.Player{ID: titleHero, Skin: skin}

	hero, v := t.bodies[titleHero], t.tanks[titleHero]
	was := heroWay(t.clock - dt)
	hero.Pos = heroWay(t.clock)
	side := hero.Dir.Perp().Mul(15)
	depth := trackDepth(1)
	v.trackL = t.track(was.Add(side), hero.Pos.Add(side), v.trackL, depth)
	v.trackR = t.track(was.Sub(side), hero.Pos.Sub(side), v.trackR, depth)
	t.raiseDust(v, hero, hero.Pos.Sub(was).Len())
	look := t.view(width, height).Add(sim.Vec2{X: x, Y: y}).Sub(hero.Pos)
	turn := mixAngle(hero.Aim, look.Angle()-hero.Dir.Angle(), 1) - hero.Aim
	hero.Aim += max(-2.4*dt, min(2.4*dt, turn))
	t.bodies[titleHero] = hero

	t.burn(t.bodies[titleFoe], 0.2)
	t.effects.step(dt)
}
