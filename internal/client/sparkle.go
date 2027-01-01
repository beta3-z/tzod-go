package client

import (
	"math"
	"slices"

	"github.com/hajimehoshi/ebiten/v2"

	"tzod/internal/sim"
)

const (
	sparkCount = 8
	sparkHaste = 2.5
	mostLit    = 0.23
	combDelay  = 0.35
	trailTime  = 0.7
	trailFade  = 6.5
)

type spark struct {
	at          [3]float32
	age         float32
	wide, power float32
	seed        int
}

func chance(seed, n int) float32 { return 0.5 + 0.5*rough(seed, n) }

func sparksOf(id uint32, clock float64, ending bool) (sparks [sparkCount]spark) {
	if ending {
		clock *= sparkHaste
	}
	for i := range sparks {
		own := int(id)*977 + i/2*131
		turn, age := math.Modf(clock/float64(1.1+1.5*chance(own, 1)) + float64(chance(own, 2)) + float64(i%2)/2)
		seed := own + i%2*53 + int(turn)*7919
		place := sim.Direction(2 * math.Pi * chance(seed, 3)).Mul(0.88 * float32(math.Sqrt(float64(chance(seed, 4)))))
		size := chance(seed, 5)
		sparks[i] = spark{onDome(place), float32(age), 0.27 + 0.15*size*size, 0.65 + 0.5*chance(seed, 6), seed}
	}
	return sparks
}

func (s spark) glow(at [3]float32, comb int) float32 {
	part := (s.age - combDelay*chance(comb, s.seed)) / (1 - combDelay)
	if part <= 0 || part >= 1 {
		return 0
	}
	far := apart(at, s.at) / s.wide * (0.7 + 0.7*chance(comb, s.seed+1))
	if far > 2 {
		return 0
	}
	rise := float32(math.Sin(float64(part) * math.Pi))
	return s.power * rise * rise * float32(math.Exp(-float64(far*far)))
}

func (d *dome) rest(sparks []spark) []float32 {
	heats := make([]float32, len(d.combs))
	for n, x := range d.combs {
		for _, s := range sparks {
			heats[n] += s.glow(x.center, n)
		}
	}
	order := slices.Sorted(slices.Values(heats))
	if dark := order[len(order)-1-int(mostLit*float32(len(order)))]; dark > 0 {
		for n := range heats {
			heats[n] = max(0, heats[n]-dark)
		}
	}
	return heats
}

func (h impact) trail(far float32, now float64) float32 {
	age := float32(now-h.at) - far/waveSpeed
	if age <= 0 || now-h.at >= trailTime {
		return 0
	}
	left := min(1, float32(trailTime-(now-h.at))*6)
	return 1.5 * h.power * left * min(1, age*40) * float32(math.Exp(-float64(age*trailFade+far*1.1)))
}

func (c *canvas) drawCombs(d *dome, sparks []spark, impacts []impact, pos, dir sim.Vec2, now float64) {
	const faintest = 0.03
	rings := [3]struct{ part, heat float32 }{{0.66, 0.16}, {0.9, 1}, {1.06, 0}}
	var vertices []ebiten.Vertex
	var indices []uint32
	k := float32(c.scale())
	put := func(p sim.Vec2, heat float32) {
		at := pos.Add(p.Rotate(dir)).Sub(c.origin).Mul(k)
		c.saw(stroke{at, dir, heat, 0, opaque})
		white := max(0, heat-0.9) * 0.6
		vertices = append(vertices, ebiten.Vertex{
			DstX: at.X, DstY: at.Y, SrcX: 1, SrcY: 1,
			ColorR: min(1, heat*0.42+white), ColorG: min(1, heat*0.66+white), ColorB: min(1, heat),
		})
	}
	points := make([][3]float32, 0, len(impacts))
	for _, h := range impacts {
		points = append(points, h.point())
	}
	rest := d.rest(sparks)
	for n, x := range d.combs {
		struck := float32(0)
		for i, h := range impacts {
			struck += h.trail(apart(x.center, points[i]), now)
		}
		heat := max(min(1, 1.5*rest[n]), min(1.5, struck)) * min(1, 3.5*x.center[2])
		if heat < faintest {
			continue
		}
		first := uint32(len(vertices))
		put(x.flat, heat*0.1)
		for _, ring := range rings {
			for _, corner := range x.corners {
				put(x.flat.Add(corner.Sub(x.flat).Mul(ring.part)), heat*ring.heat)
			}
		}
		for i := range uint32(6) {
			a, b := first+1+i, first+1+(i+1)%6
			indices = append(indices, first, a, b)
			for range len(rings) - 1 {
				indices = append(indices, a, b, a+6, b, a+6, b+6)
				a, b = a+6, b+6
			}
		}
	}
	if len(indices) > 0 {
		c.dst.DrawTriangles32(vertices, indices, whitePixel(), &ebiten.DrawTrianglesOptions{ColorScaleMode: ebiten.ColorScaleModePremultipliedAlpha})
	}
}
