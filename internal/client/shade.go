package client

import (
	"image"

	"github.com/hajimehoshi/ebiten/v2"

	"tzod/internal/sim"
)

const (
	shadeScale = 2
	shadeDepth = 0.5
)

var shadeReach = sim.Vec2{X: 11, Y: 15}

type shade struct {
	img      *ebiten.Image
	vertices []ebiten.Vertex
	indices  []uint32
	cut      quads
	origin   sim.Vec2
	any      bool
}

func castsShade(k sim.Kind) bool { return k == sim.KindBrick || k == sim.KindConcrete }

func (g *game) prepareShade(size image.Point, origin sim.Vec2) {
	s := &g.assets.shade
	if s.any = g.modern(); !s.any {
		return
	}
	s.origin = sim.Vec2{X: floorTo(origin.X, shadeScale), Y: floorTo(origin.Y, shadeScale)}
	s.img = resized(s.img, size.Div(shadeScale).Add(image.Pt(2, 2)))
	s.img.Clear()
	s.vertices, s.indices = s.vertices[:0], s.indices[:0]
	c := &canvas{dst: s.img, sprites: g.assets.sprites, origin: s.origin}
	from, to := blockAt(origin), blockAt(origin.Add(sim.Vec2{X: float32(size.X), Y: float32(size.Y)}))
	for y := from[1] - 1; y <= to[1]; y++ {
		for x := from[0] - 1; x <= to[0]; x++ {
			for _, id := range g.grid[[2]int{x, y}] {
				if w := g.walls[id]; castsShade(w.kind) && w.corner == 0 {
					s.block(w.pos)
				} else if castsShade(w.kind) {
					s.corner(c, c.sprites.get(wallSprite(w.kind, w.corner)), w.pos)
				}
			}
		}
	}
	s.cutCorners(c)
	if len(s.indices) > 0 {
		s.img.DrawTriangles32(s.vertices, s.indices, whitePixel(), &ebiten.DrawTrianglesOptions{})
	}
}

func (s *shade) block(pos sim.Vec2) {
	const half = block / 2
	first := uint32(len(s.vertices))
	for _, p := range [6]sim.Vec2{
		{X: -half, Y: -half}, {X: half, Y: -half}, {X: half + shadeReach.X, Y: -half + shadeReach.Y},
		{X: half + shadeReach.X, Y: half + shadeReach.Y}, {X: -half + shadeReach.X, Y: half + shadeReach.Y}, {X: -half, Y: half},
	} {
		p = p.Add(pos).Sub(s.origin).Mul(1. / shadeScale)
		s.vertices = append(s.vertices, ebiten.Vertex{DstX: p.X, DstY: p.Y, SrcX: 1, SrcY: 1, ColorA: 1})
	}
	for i := range uint32(4) {
		s.indices = append(s.indices, first, first+1+i, first+2+i)
	}
}

func (s *shade) corner(c *canvas, look *sprite, pos sim.Vec2) {
	const steps = 6
	if s.cut.sheet != look.sheet {
		s.cutCorners(c)
		s.cut.sheet = look.sheet
	}
	for i := range steps {
		s.cut.add(c, look, 0, pos.Add(shadeReach.Mul(float32(i)/(steps-1))), toRight, block, block)
	}
}

func (s *shade) cutCorners(c *canvas) {
	if len(s.cut.indices) > 0 {
		for i := range s.cut.vertices {
			v := &s.cut.vertices[i]
			v.DstX, v.DstY = v.DstX/shadeScale, v.DstY/shadeScale
			v.ColorR, v.ColorG, v.ColorB = 0, 0, 0
		}
		c.dst.DrawTriangles32(s.cut.vertices, s.cut.indices, s.cut.sheet, &ebiten.DrawTrianglesOptions{Filter: ebiten.FilterLinear})
	}
	s.cut.clear()
}

func (c *canvas) drawShade(s *shade) {
	op := &ebiten.DrawImageOptions{Filter: ebiten.FilterLinear}
	op.GeoM.Scale(shadeScale, shadeScale)
	op.GeoM.Translate(float64(s.origin.X-c.origin.X), float64(s.origin.Y-c.origin.Y))
	op.GeoM.Scale(c.scale(), c.scale())
	op.ColorScale.ScaleAlpha(shadeDepth)
	c.dst.DrawImage(s.img, op)
}
