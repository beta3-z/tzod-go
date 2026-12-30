package sim

import (
	"cmp"
	"maps"
	"slices"
)

type blast struct{ damage, radius, delay float32 }

var blasts = map[Kind]blast{
	KindExplosionBig:      {90, 128, 0.10},
	KindExplosionStandard: {150, 70, 0.03},
}

func (w *World) explode(kind Kind, pos Vec2, by *Player, amount float32) {
	w.explodeAfter(blasts[kind].delay, kind, pos, by, amount)
}

func (w *World) explodeAfter(delay float32, kind Kind, pos Vec2, by *Player, amount float32) {
	b := blasts[kind]
	if amount == 0 {
		amount = b.damage
	}
	w.emit(Event{Type: EventExplosion, Kind: kind, Pos: pos})
	w.after(delay, func() { w.boom(pos, b.radius, amount, by) })
}

type fuse struct {
	at     float64
	kind   Kind
	pos    Vec2
	amount float32
}

func (w *World) lightFuse(p *Projectile, delay float32, kind Kind, pos Vec2, amount float32) {
	if p.serial != 0 {
		w.fuses[p.serial] = fuse{at: w.time + float64(delay), kind: kind, pos: pos, amount: amount}
	}
}

func (w *World) burnFuses() {
	before := float64(w.tick-1) * tickSeconds
	inOrder := func(a, b uint32) int {
		return cmp.Or(cmp.Compare(w.fuses[a].at, w.fuses[b].at), cmp.Compare(a, b))
	}
	for _, serial := range slices.SortedFunc(maps.Keys(w.fuses), inOrder) {
		if f := w.fuses[serial]; f.at >= before && f.at < w.time {
			w.boom(f.pos, blasts[f.kind].radius, f.amount, nil)
		}
	}
}

func (w *World) boom(pos Vec2, radius, amount float32, by *Player) {
	var affected []*Body
	r := Vec2{radius, radius}
	x0, y0 := floorInt((pos.X-r.X)/cellSize-0.5), floorInt((pos.Y-r.Y)/cellSize-0.5)
	x1, y1 := floorInt((pos.X+r.X)/cellSize+0.5), floorInt((pos.Y+r.Y)/cellSize+0.5)
	for y := max(y0, w.cellTop); y <= min(y1, w.cellTop+w.cellRow-1); y++ {
		for x := max(x0, w.cellLeft); x <= min(x1, w.cellLeft+w.cellCols-1); x++ {
			for _, b := range slices.Backward(w.cells[w.cellIndex(x, y)]) {
				affected = append(affected, b)
			}
		}
	}

	wave := blastWave{nodes: map[[2]int]*blastNode{}}
	for _, b := range affected {
		if b.Kind == KindConcrete {
			wave.nodes[blockOf(b.Pos)] = &blastNode{closed: true}
		}
	}
	for _, b := range affected {
		if b.dead {
			continue
		}
		way := b.Pos.Sub(pos)
		d := way.Len()
		if d > radius {
			continue
		}
		if seen, _, _ := w.traceNearest(nil, pos, way); seen != nil && seen != b {
			d = wave.distance(blockOf(pos), blockOf(b.Pos), radius)
			if d < 0 {
				continue
			}
		}
		hurt := max(0, amount*(1-d/radius))
		if d > 1e-5 {
			w.shove(b, way.Mul(hurt/d), b.Pos, hurt)
		}
		w.damage(b, damage{hurt, pos, by})
	}
}

func blockOf(p Vec2) [2]int {
	return [2]int{floorInt(p.X / BlockSize), floorInt(p.Y / BlockSize)}
}

type blastNode struct {
	distance int
	closed   bool
	checked  bool
}

type blastWave struct{ nodes map[[2]int]*blastNode }

func (f *blastWave) at(p [2]int) *blastNode {
	n := f.nodes[p]
	if n == nil {
		n = &blastNode{}
		f.nodes[p] = n
	}
	return n
}

var (
	blastSteps = [8][2]int{{0, -1}, {0, 1}, {-1, 0}, {1, 0}, {-1, -1}, {1, 1}, {1, -1}, {-1, 1}}
	blastSides = [4][2]int{{0, 2}, {1, 3}, {3, 0}, {2, 1}}
)

func (f *blastWave) distance(from, to [2]int, limit float32) float32 {
	for _, n := range f.nodes {
		n.checked = false
	}
	real := func(n *blastNode) float32 { return float32(n.distance) / 12 * BlockSize }

	start := f.at(from)
	start.checked, start.distance = true, 0
	for queue := [][2]int{from}; len(queue) > 0; queue = queue[1:] {
		at := queue[0]
		node := f.at(at)
		if at == to {
			return real(node)
		}
		for i, s := range blastSteps {
			cost := 12
			if i > 3 {
				side := func(k int) bool {
					d := blastSteps[blastSides[i-4][k]]
					return f.at([2]int{at[0] + d[0], at[1] + d[1]}).closed
				}
				if side(0) && side(1) {
					continue
				}
				cost = 17
			}
			p := [2]int{at[0] + s[0], at[1] + s[1]}
			next := f.at(p)
			if next.closed || next.checked && next.distance <= node.distance+cost {
				continue
			}
			next.checked, next.distance = true, node.distance+cost
			if real(next) <= limit {
				queue = append(queue, p)
			}
		}
	}
	return -1
}
