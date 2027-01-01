package client

import (
	"math"
	"slices"

	"github.com/hajimehoshi/ebiten/v2"

	"tzod/internal/sim"
)

type markKind int

const (
	markScratch markKind = iota
	markChip
	markSoot
	markKinds
)

const (
	markLooks = 4
	markShare = 0.05
	hullHalf  = 17
)

type mark struct {
	kind markKind
	look int
	at   sim.Vec2
	turn float32
	size float32
}

type strike struct {
	pos   sim.Vec2
	body  uint32
	blast bool
	at    float64
}

type wear struct {
	marks   []mark
	hurt    float32
	turn    float32
	picture *sprite
	looks   int
	skin    string
	stale   bool
}

func (g *game) noteStrike(e sim.Event) {
	const memory = 0.4
	g.strikes = slices.DeleteFunc(g.strikes, func(s strike) bool { return g.clock-s.at > memory })
	switch {
	case e.Type == sim.EventHit && e.Body != 0:
		g.strikes = append(g.strikes, strike{pos: e.Pos, body: e.Body, at: g.clock})
	case e.Type == sim.EventExplosion:
		g.strikes = append(g.strikes, strike{pos: e.Pos, blast: true, at: g.clock})
	}
}

func (g *game) strikeOn(s sim.BodyState) *strike {
	var nearest *strike
	best := float32(150)
	for i := range slices.Backward(g.strikes) {
		hit := &g.strikes[i]
		if !hit.blast {
			if hit.body == s.ID {
				return hit
			}
			continue
		}
		if d := hit.pos.Sub(s.Pos).Len(); d < best {
			nearest, best = hit, d
		}
	}
	return nearest
}

func (w *wear) follow(s sim.BodyState, by *strike) {
	if s.HealthMax <= 0 {
		return
	}
	hurt := max(0, min(1, 1-s.Health/s.HealthMax))
	if hurt == w.hurt {
		return
	}
	w.hurt, w.stale = hurt, true
	if hurt == 0 {
		w.marks, w.turn = nil, rnd(4)
		return
	}
	want := int(math.Ceil(float64(hurt / markShare)))
	if extra := len(w.marks) - want; extra > 0 {
		w.marks = slices.Delete(w.marks, 0, extra)
	}
	for len(w.marks) < want {
		w.marks = append(w.marks, newMark(s, by, float32(len(w.marks))))
	}
}

func newMark(s sim.BodyState, by *strike, before float32) mark {
	m := mark{
		kind: markKind(rnd(float32(markKinds))), look: int(rnd(markLooks)),
		at: sim.Vec2{X: rnd(2*hullHalf) - hullHalf, Y: rnd(2*hullHalf) - hullHalf}, turn: rnd(2 * math.Pi), size: 0.8 + rnd(0.6),
	}
	if by == nil {
		return m
	}
	way := by.pos.Sub(s.Pos)
	way = sim.Vec2{X: way.Dot(s.Dir), Y: way.Dot(s.Dir.Perp())}
	far := max(abs(way.X), abs(way.Y))
	if far < 1 {
		return m
	}
	spread := float32(5)
	if by.blast {
		spread = 9
		m.size += 0.3
		if m.kind == markScratch {
			m.kind = markSoot
		}
	} else if m.kind == markSoot {
		m.kind = markChip
	}
	edge := way.Mul(min(1, (hullHalf-3)/far)).Add(rndVec(rnd(spread + before*0.6)))
	m.at = sim.Vec2{X: max(-hullHalf, min(hullHalf, edge.X)), Y: max(-hullHalf, min(hullHalf, edge.Y))}
	return m
}

func (w *wear) drop() {
	if w.picture != nil {
		w.picture.frames[0].Deallocate()
		w.picture = nil
	}
}

func (w *wear) look(a *assets, skin string) *sprite {
	if w.hurt == 0 || w.picture == nil || w.looks != a.themeLoads || w.skin != skin {
		return a.sprites.get(skin)
	}
	return w.picture
}

func (g *game) prepareWear(c *canvas) {
	for s := range inOrder(g.bodies) {
		if v := g.tanks[s.ID]; v != nil && s.Kind == sim.KindTank && c.visible(g.bodyNow(s).Pos, 2*block) {
			v.wear.paint(g.assets, g.skinOf(s))
		}
	}
}

func (w *wear) paint(a *assets, skin string) {
	clean, marks := a.sprites.get(skin), a.sprites["wear"]
	if w.hurt == 0 || marks == nil {
		w.drop()
		return
	}
	if !w.stale && w.picture != nil && w.looks == a.themeLoads && w.skin == skin {
		return
	}
	size := clean.frames[0].Bounds().Size()
	if w.picture == nil || w.picture.frames[0].Bounds().Size() != size {
		w.drop()
		w.picture = &sprite{frames: []*ebiten.Image{ebiten.NewImage(size.X, size.Y)}}
	}
	img := w.picture.frames[0]
	w.picture.width, w.picture.height, w.picture.pivot = clean.width, clean.height, clean.pivot
	w.looks, w.skin, w.stale = a.themeLoads, skin, false

	img.Clear()
	img.DrawImage(clean.frames[0], nil)
	put := func(name string, frame int, at sim.Vec2, turn, scale, alpha float32) {
		s := a.sprites.get(name)
		op := &ebiten.DrawImageOptions{Blend: ebiten.BlendSourceAtop, Filter: ebiten.FilterLinear}
		cell := s.frames[frame].Bounds().Size()
		op.GeoM.Scale(float64(s.width/float32(cell.X)), float64(s.height/float32(cell.Y)))
		op.GeoM.Translate(float64(-s.width/2), float64(-s.height/2))
		op.GeoM.Scale(float64(scale), float64(scale))
		op.GeoM.Rotate(float64(turn))
		op.GeoM.Translate(float64(clean.pivot.X+at.X), float64(clean.pivot.Y+at.Y))
		op.GeoM.Scale(float64(float32(size.X)/clean.width), float64(float32(size.Y)/clean.height))
		op.ColorScale.ScaleAlpha(alpha)
		img.DrawImage(s.frames[frame], op)
	}
	put("wear_dust", 0, sim.Vec2{}, float32(int(w.turn))*math.Pi/2, 1, w.hurt)
	for _, m := range w.marks {
		put("wear", int(m.kind)*markLooks+m.look, m.at, m.turn, m.size, 1)
	}
}
