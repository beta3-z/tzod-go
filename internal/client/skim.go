package client

import (
	"math"

	"tzod/internal/sim"
)

type wake struct{ width, depth float32 }

var wakes = map[sim.Kind]wake{
	sim.KindRocket:     {3.2, 0.26},
	sim.KindTankBullet: {2.8, 0.26},
	sim.KindPlasmaClod: {3.6, 0.23},
	sim.KindBFGCore:    {7, 0.27},
	sim.KindACBullet:   {2, 0.16},
	sim.KindDisk:       {2.6, 0.2},
	sim.KindBullet:     {1.6, 0.081},
	sim.KindGaussRay:   {3.6, 0.35},
}

func (p *pool) wetAt(at sim.Vec2) bool {
	x, y := int(math.Floor(float64(at.X/poolCell)))-p.left, int(math.Floor(float64(at.Y/poolCell)))-p.top
	return x >= 0 && y >= 0 && x < p.width && y < p.height && p.wet[y*p.width+x]
}

func (g *game) skim(from, to sim.Vec2, kind sim.Kind) {
	w, leaves := wakes[kind]
	way := to.Sub(from)
	length := way.Len()
	if !leaves || length == 0 || !g.ready() {
		return
	}
	const step, whole = 2, 4
	dir := way.Mul(1 / length)
	side := dir.Perp()
	count := int(math.Ceil(float64(length / step)))
	part := length / float32(count) / whole
	for i := range count {
		at := from.Add(way.Mul((float32(i) + 0.5) / float32(count)))
		if !g.pool.wetAt(at) {
			continue
		}
		g.pool.lift(at, w.width, -w.depth*part)
		for _, k := range [2]float32{-1, 1} {
			g.pool.lift(at.Add(side.Mul(k*w.width*1.5)), w.width, 0.5*w.depth*part)
		}
	}
}
