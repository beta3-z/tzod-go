package client

import (
	"image"
	"image/color"
	"math"
	"sync"

	"github.com/hajimehoshi/ebiten/v2"

	"tzod/internal/sim"
)

const (
	coverSide = 96
)

var coverVeil, hintVeil, dangerVeil = veil(0.75), veil(0.45), veil(0.27)

func veil(kept float64) func() *ebiten.Image {
	return sync.OnceValue(func() *ebiten.Image {
		img := ebiten.NewImage(coverSide, coverSide)
		shown := uint8(kept * 255)
		img.Fill(color.RGBA{shown, shown, shown, shown})
		return img
	})
}

type cover struct {
	img    *ebiten.Image
	origin sim.Vec2
	tank   uint32
}

func (g *game) underWood(p sim.Vec2) bool {
	const around = 24
	for _, d := range [5]sim.Vec2{{}, {X: around}, {X: -around}, {Y: around}, {Y: -around}} {
		if g.wood[blockAt(p.Add(d))] {
			return true
		}
	}
	return false
}

func (g *game) prepareCover(detail int) {
	v := &g.assets.cover
	v.tank = 0
	s, ok := g.bodies[g.own.ID]
	if !g.alive || !ok || s.PlayerID != g.me {
		return
	}
	if s = g.bodyNow(s); !g.underWood(s.Pos) {
		return
	}
	if side := coverSide * detail; v.img == nil || v.img.Bounds().Dx() != side {
		if v.img != nil {
			v.img.Deallocate()
		}
		v.img = ebiten.NewImage(side, side)
	}
	v.img.Clear()
	corner := func(x float32) float32 { return float32(math.Floor(float64(x))) - coverSide/2 }
	v.origin, v.tank = sim.Vec2{X: corner(s.Pos.X), Y: corner(s.Pos.Y)}, s.ID
	c := &canvas{dst: v.img, sprites: g.assets.sprites, origin: v.origin, detail: detail}
	g.drawTank(c, s)
	g.drawGun(c, s)
	op := &ebiten.DrawImageOptions{Blend: ebiten.BlendDestinationIn}
	op.GeoM.Scale(c.scale(), c.scale())
	v.img.DrawImage(coverVeil(), op)
}

func (g *game) drawCovered(c *canvas, bodies []sim.BodyState) {
	v := &g.assets.cover
	if v.tank == 0 {
		return
	}
	at := v.origin.Sub(c.origin)
	op := &ebiten.DrawImageOptions{}
	op.GeoM.Translate(float64(at.X)*c.scale(), float64(at.Y)*c.scale())
	c.dst.DrawImage(v.img, op)
	for _, s := range bodies {
		if s.ID == v.tank {
			g.drawLabels(c, s)
		}
	}
}

type hints struct {
	img, leaves *ebiten.Image
	any         bool
}

func (g *game) underLeaves(from, to [2]int) map[[2]int]bool {
	covered := map[[2]int]bool{}
	for y := from[1] - 1; y <= to[1]+1; y++ {
		for x := from[0] - 1; x <= to[0]+1; x++ {
			g.woodAt([2]int{x, y}, func(_ int, pos sim.Vec2) { covered[blockAt(pos)] = true })
		}
	}
	return covered
}

func (g *game) hiddenThings(size image.Point, origin sim.Vec2) (blocks [][2]int, turrets, crates []sim.BodyState, mines, items []sim.ItemState) {
	from, to := blockAt(origin), blockAt(origin.Add(sim.Vec2{X: float32(size.X), Y: float32(size.Y)}))
	covered := g.underLeaves(from, to)
	for y := from[1]; y <= to[1]; y++ {
		for x := from[0]; x <= to[0]; x++ {
			if at := [2]int{x, y}; covered[at] && len(g.grid[at]) > 0 {
				blocks = append(blocks, at)
			}
		}
	}
	for s := range inOrder(g.bodies) {
		switch {
		case !g.underWood(s.Pos):
		case s.Kind.IsTurret():
			turrets = append(turrets, s)
		case s.Kind == sim.KindCrate:
			crates = append(crates, s)
		}
	}
	for i := range inOrder(g.items) {
		switch {
		case !i.Visible || !g.underWood(i.Pos):
		case i.Kind == sim.KindMine:
			mines = append(mines, i)
		default:
			items = append(items, i)
		}
	}
	return blocks, turrets, crates, mines, items
}

func (g *game) hiddenWater(size image.Point, origin sim.Vec2) (pools [][2]int) {
	area, _ := g.seenWater(size, origin)
	for y := area.Min.Y; y < area.Max.Y; y++ {
		for x := area.Min.X; x < area.Max.X; x++ {
			leaves := false
			for _, d := range around {
				leaves = leaves || g.wood[[2]int{x + d[0], y + d[1]}]
			}
			if at := [2]int{x, y}; leaves || g.wood[at] {
				pools = append(pools, at)
			}
		}
	}
	return pools
}

func (g *game) prepareHints(size image.Point, origin sim.Vec2, detail int) {
	h := &g.assets.hints
	h.any = false
	if leavesAreThin := !g.has("wood_light"); leavesAreThin {
		return
	}
	blocks, turrets, crates, mines, items := g.hiddenThings(size, origin)
	pools := g.hiddenWater(size, origin)
	if len(pools)+len(blocks)+len(turrets)+len(crates)+len(mines)+len(items) == 0 {
		return
	}
	h.any = true
	h.img, h.leaves = resized(h.img, size.Mul(detail)), resized(h.leaves, size.Mul(detail))
	h.img.Clear()
	c := &canvas{dst: h.img, sprites: g.assets.sprites, origin: origin, detail: detail}
	for _, s := range turrets {
		g.drawTurret(c, g.bodyNow(s))
	}
	for _, i := range mines {
		g.drawItem(c, i)
	}
	if len(turrets)+len(mines) > 0 {
		c.thin(dangerVeil())
	}
	for _, at := range pools {
		g.drawWater(c, at, deepFrame)
	}
	for _, at := range blocks {
		for _, id := range g.grid[at] {
			g.drawWall(c, g.walls[id])
		}
	}
	for _, s := range crates {
		g.drawCrate(c, g.bodyNow(s))
	}
	for _, i := range items {
		g.drawItem(c, i)
	}
	c.thin(hintVeil())
	g.keepUnderLeaves(c, h.leaves)
}

func (g *game) keepUnderLeaves(c *canvas, leaves *ebiten.Image) {
	leaves.Clear()
	on := &canvas{dst: leaves, sprites: c.sprites, origin: c.origin, detail: c.detail}
	size := c.size()
	from, to := blockAt(c.origin), blockAt(c.origin.Add(sim.Vec2{X: float32(size.X), Y: float32(size.Y)}))
	for y := from[1] - 1; y <= to[1]+1; y++ {
		for x := from[0] - 1; x <= to[0]+1; x++ {
			g.drawWood(on, [2]int{x, y}, middleOf([2]int{x, y}), "wood", opaque)
		}
	}
	c.dst.DrawImage(leaves, &ebiten.DrawImageOptions{Blend: ebiten.BlendDestinationIn})
}

func (c *canvas) thin(pattern *ebiten.Image) {
	const step = coverSide
	dots := subImage(pattern, 0, 0, step, step)
	size, origin := c.size(), c.origin
	first := func(x float32) float64 { return math.Floor(float64(x)/step) * step }
	for y := first(origin.Y); y < float64(origin.Y)+float64(size.Y); y += step {
		for x := first(origin.X); x < float64(origin.X)+float64(size.X); x += step {
			op := &ebiten.DrawImageOptions{Blend: ebiten.BlendDestinationIn}
			op.GeoM.Translate(x-float64(origin.X), y-float64(origin.Y))
			op.GeoM.Scale(c.scale(), c.scale())
			c.dst.DrawImage(dots, op)
		}
	}
}

func (c *canvas) drawHints(h *hints) {
	if h.any {
		c.dst.DrawImage(h.img, nil)
	}
}
