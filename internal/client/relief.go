package client

import (
	_ "embed"
	"image"
	"math"

	"github.com/hajimehoshi/ebiten/v2"

	"tzod/internal/sim"
)

var (
	//go:embed aim.kage
	aimProgram []byte
	//go:embed relief.kage
	reliefProgram []byte
	//go:embed shine.kage
	shineProgram []byte
)

const (
	reliefFolder = "relief/"
	topOfGround  = 0.8
	topOfThings  = 0.42
)

type relief struct {
	aim, normals        *ebiten.Image
	aiming, turn, shine *ebiten.Shader
	quads               quads
	any                 bool
}

type quads struct {
	sheet    *ebiten.Image
	top      float32
	vertices []ebiten.Vertex
	indices  []uint32
}

func (q *quads) add(c *canvas, s *sprite, frame int, pos, dir sim.Vec2, width, height float32) {
	from := s.frames[max(0, min(frame, len(s.frames)-1))].Bounds()
	pivot := sim.Vec2{X: s.pivot.X * width / s.width, Y: s.pivot.Y * height / s.height}
	first, k := uint32(len(q.vertices)), float32(c.scale())
	for i := range 4 {
		right, down := i&1, i>>1
		x, y := float32(right)*width-pivot.X, float32(down)*height-pivot.Y
		q.vertices = append(q.vertices, ebiten.Vertex{
			DstX: (pos.X - c.origin.X + x*dir.X - y*dir.Y) * k, DstY: (pos.Y - c.origin.Y + x*dir.Y + y*dir.X) * k,
			SrcX: float32(from.Min.X + right*from.Dx()), SrcY: float32(from.Min.Y + down*from.Dy()),
			ColorR: 1, ColorG: 1, ColorB: 1, ColorA: 1, Custom0: dir.X, Custom1: dir.Y, Custom2: 1, Custom3: q.top,
		})
	}
	q.indices = append(q.indices, first, first+1, first+2, first+1, first+2, first+3)
}

func (q *quads) clear() { q.sheet, q.vertices, q.indices = nil, q.vertices[:0], q.indices[:0] }

func (r *relief) flush(c *canvas) {
	if q := &r.quads; q.sheet != nil && len(q.indices) > 0 {
		c.dst.DrawTrianglesShader32(q.vertices, q.indices, r.turn, &ebiten.DrawTrianglesShaderOptions{Images: [4]*ebiten.Image{q.sheet}})
	}
	r.quads.clear()
}

func (r *relief) put(c *canvas, name string, frame int, pos, dir sim.Vec2, side float32) {
	s := c.sprites[reliefFolder+name]
	if s == nil {
		return
	}
	width, height := s.width, s.height
	if side > 0 {
		width, height = side, side
	}
	if !c.visible(pos, max(width, height)) {
		return
	}
	if r.quads.sheet != s.sheet {
		r.flush(c)
		r.quads.sheet = s.sheet
	}
	r.quads.add(c, s, frame, pos, dir, width, height)
}

func floorTo(x, step float32) float32 { return float32(math.Floor(float64(x/step))) * step }

func (r *relief) load() {
	if r.aiming == nil {
		r.aiming, r.turn, r.shine = mustShader(aimProgram), mustShader(reliefProgram), mustShader(shineProgram)
	}
}

func (g *game) prepareRelief(size image.Point, origin sim.Vec2, detail int) {
	r, m := &g.assets.relief, &g.assets.lightMap
	r.any = m.lit && !g.assets.flat && g.has(reliefFolder+"concrete_wall")
	if !r.any {
		return
	}
	r.load()
	r.aim = resized(r.aim, m.img.Bounds().Size())
	r.aim.Clear()
	r.aim.DrawTrianglesShader32(m.vertices, m.indices, r.aiming, &ebiten.DrawTrianglesShaderOptions{
		Blend: ebiten.BlendLighter, Images: [4]*ebiten.Image{g.assets.sprites.get("glow").frames[0]},
	})
	r.normals = resized(r.normals, size.Mul(detail))
	r.normals.Clear()
	g.drawRelief(r, &canvas{dst: r.normals, sprites: g.assets.sprites, origin: origin, detail: detail})
}

func (g *game) drawRelief(r *relief, c *canvas) {
	r.quads.clear()
	r.quads.top = topOfGround
	size := c.size()
	view := sim.Vec2{X: float32(size.X), Y: float32(size.Y)}
	if s := g.assets.sprites[reliefFolder+"background"]; s != nil {
		for y := floorTo(c.origin.Y, s.height); y < c.origin.Y+view.Y; y += s.height {
			for x := floorTo(c.origin.X, s.width); x < c.origin.X+view.X; x += s.width {
				r.put(c, "background", 0, sim.Vec2{X: x, Y: y}, toRight, 0)
			}
		}
		r.flush(c)
	}
	from, to := blockAt(c.origin), blockAt(c.origin.Add(view))
	g.flattenWater(r, c, image.Rect(from[0]-1, from[1]-1, to[0]+2, to[1]+2))

	r.quads.top = topOfThings
	walls := map[string][]*wall{}
	for y := from[1] - 1; y <= to[1]+1; y++ {
		for x := from[0] - 1; x <= to[0]+1; x++ {
			for _, id := range g.grid[[2]int{x, y}] {
				if w := g.walls[id]; w.kind == sim.KindBrick || w.kind == sim.KindConcrete {
					name := wallSprite(w.kind, w.corner)
					walls[name] = append(walls[name], w)
				}
			}
		}
	}
	for name, same := range walls {
		for _, w := range same {
			r.put(c, name, g.wallFrame(w), w.pos, toRight, block)
		}
	}
	for s := range inOrder(g.bodies) {
		s = g.bodyNow(s)
		switch {
		case s.Kind == sim.KindCrate:
			r.put(c, crateSprite(s.HealthMax), 0, s.Pos, s.Dir, 0)
		case s.Kind.IsTurret():
			platform, gun := turretSprites(s.Kind)
			r.put(c, platform, 0, s.Pos, s.Dir, 0)
			if s.Charge >= 1 {
				r.put(c, gun, 0, s.Pos, sim.Direction(s.Aim), 0)
			}
		case s.Kind == sim.KindTank:
			r.put(c, "skin/"+g.players[s.PlayerID].Skin, 0, s.Pos, s.Dir, 0)
			r.put(c, gunSprites[s.Weapon], 0, s.Pos, s.Dir.Rotate(sim.Direction(s.Aim)), 0)
		}
	}
	r.flush(c)
	for y := from[1] - 1; y <= to[1]+1; y++ {
		for x := from[0] - 1; x <= to[0]+1; x++ {
			g.woodAt([2]int{x, y}, func(frame int, pos sim.Vec2) { r.put(c, "wood", frame, pos, toRight, 0) })
		}
	}
	r.flush(c)
}

func (g *game) flattenWater(r *relief, c *canvas, area image.Rectangle) {
	s := g.assets.sprites["water_wet"]
	if s == nil || len(g.water) == 0 {
		return
	}
	r.quads.sheet = s.sheet
	g.waterCells(c, s, area, &r.quads)
	for i := range r.quads.vertices {
		r.quads.vertices[i].Custom2 = 0
	}
	r.flush(c)
}

func (c *canvas) shineOnRelief(m *lightMap, r *relief) {
	size := c.dst.Bounds().Size()
	k := 1 / (float32(c.scale()) * lightScale)
	shift := c.origin.Sub(m.origin).Mul(1. / lightScale)
	for pass, blend := range []ebiten.Blend{brighten, ebiten.BlendLighter} {
		corners := make([]ebiten.Vertex, 4)
		for i := range corners {
			x, y := float32(i&1*size.X), float32(i>>1*size.Y)
			corners[i] = ebiten.Vertex{DstX: x, DstY: y, SrcX: x*k + shift.X, SrcY: y*k + shift.Y, Custom0: x, Custom1: y, Custom2: float32(pass)}
		}
		c.dst.DrawTrianglesShader(corners, []uint16{0, 1, 2, 1, 2, 3}, r.shine, &ebiten.DrawTrianglesShaderOptions{
			Blend: blend, Images: [4]*ebiten.Image{m.img, r.aim, r.normals},
		})
	}
}
