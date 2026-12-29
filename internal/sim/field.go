package sim

import (
	"math"
	"slices"
)

// field is the map for the path search. Its nodes are corners of blocks, so a
// tank going from node to node takes a 2x2 block square.
type field struct {
	width, height int
	left, top     int // in blocks
	cells         []fieldCell
	session       uint32
	open          heap[int, int]
}

type fieldCell struct {
	bodies  []*Body
	flags   uint8
	edge    bool
	session uint32
	before  int  // cost of the path to this node
	from    int8 // step that has led here
}

func newField(left, top, width, height int) *field {
	f := &field{left: left, top: top, width: width + 1, height: height + 1}
	f.cells = make([]fieldCell, f.width*f.height)
	for i := range f.cells {
		x, y := i%f.width, i/f.width
		f.cells[i].edge = x == 0 || y == 0 || x == f.width-1 || y == f.height-1
		f.cells[i].update()
	}
	return f
}

func (c *fieldCell) update() {
	c.flags = 0
	if c.edge {
		c.flags = obstacleEdge
	}
	for _, b := range c.bodies {
		c.flags |= b.Kind.obstacle()
	}
}

type fieldArea struct{ x0, y0, x1, y1 int }

func (f *field) area(b *Body) fieldArea {
	r := b.radius() / BlockSize
	x, y := b.Pos.X/BlockSize, b.Pos.Y/BlockSize
	clampX := func(v float32) int { return min(max(floorInt(v+0.5)-f.left, 0), f.width-1) }
	clampY := func(v float32) int { return min(max(floorInt(v+0.5)-f.top, 0), f.height-1) }
	return fieldArea{clampX(x - r), clampY(y - r), clampX(x + r), clampY(y + r)}
}

func (f *field) each(a fieldArea, do func(c *fieldCell)) {
	for x := a.x0; x <= a.x1; x++ {
		for y := a.y0; y <= a.y1; y++ {
			do(&f.cells[y*f.width+x])
		}
	}
}

func (f *field) add(b *Body) {
	free := f.freeCorner(b)
	f.each(f.area(b), func(c *fieldCell) {
		if c != free {
			c.bodies = append(c.bodies, b)
			c.flags |= b.Kind.obstacle()
		}
	})
}

func (f *field) remove(b *Body, a fieldArea) {
	f.each(a, func(c *fieldCell) {
		if i := slices.Index(c.bodies, b); i >= 0 {
			c.bodies = slices.Delete(c.bodies, i, i+1)
			c.update()
		}
	})
}

// freeCorner returns the node that is passable thanks to the cut corner.
func (f *field) freeCorner(b *Body) *fieldCell {
	if b.Corner == 0 {
		return nil
	}
	x, y := floorInt(b.Pos.X/BlockSize), floorInt(b.Pos.Y/BlockSize)
	if b.Corner == 1 || b.Corner == 4 {
		x++
	}
	if b.Corner <= 2 {
		y++
	}
	x, y = min(max(x-f.left, 0), f.width-1), min(max(y-f.top, 0), f.height-1)
	return &f.cells[y*f.width+x]
}

func (f *field) node(p Vec2) int {
	x, y := floorInt(p.X/BlockSize+0.5)-f.left, floorInt(p.Y/BlockSize+0.5)-f.top
	if x < 0 || y < 0 || x >= f.width || y >= f.height {
		return -1
	}
	return y*f.width + x
}

const (
	stepCost     = 985
	diagonalCost = 1393
)

var (
	pathDX = [8]int{1, 1, 0, -1, -1, -1, 0, 1}
	pathDY = [8]int{0, 1, 1, 1, 0, -1, -1, -1}
	// Cost of a turn by 45 degrees multiplied by the index.
	turnCost = [8]int{0, stepCost / 5, stepCost, stepCost * 2, stepCost * 3, stepCost * 2, stepCost, stepCost / 5}
)

// findPath runs A* and returns the length of the path in blocks, or -1. Then
// trace restores the path itself. Walls are passable if wallPenalty is not 0.
func (f *field) findPath(from, dir, to Vec2, maxLength float32, wallPenalty int) float32 {
	start, end := f.node(from), f.node(to)
	mask := uint8(0xff)
	if wallPenalty > 0 {
		mask &^= obstacleBreakable
	}
	if start < 0 || end < 0 || f.cells[start].flags&mask != 0 {
		return -1
	}
	limit := int(maxLength * stepCost)
	estimate := func(i int) int {
		dx, dy := i%f.width-end%f.width, i/f.width-end/f.width
		dx, dy = max(dx, -dx), max(dy, -dy)
		return max(dx, dy)*stepCost + min(dx, dy)*(diagonalCost-stepCost)
	}

	f.session++
	f.open.clear()
	c := &f.cells[start]
	c.session, c.before = f.session, 0
	c.from = int8(int(dir.Angle()/twoPi*8+0.5) & 7)
	f.open.push(estimate(start), start)
	for f.open.len() > 0 {
		_, at := f.open.top()
		if at == end {
			break
		}
		f.open.pop()
		current := &f.cells[at]
		for i := range 8 {
			n := at + pathDY[i]*f.width + pathDX[i] // edges are closed, so it is inside
			next := &f.cells[n]
			if next.flags&mask != 0 {
				continue
			}
			cost := stepCost
			if i%2 == 1 {
				cost = diagonalCost
			}
			if next.flags != 0 {
				cost *= wallPenalty
			}
			before := current.before + cost + turnCost[(i-int(current.from))&7]
			if next.session == f.session && before >= next.before {
				continue
			}
			next.session, next.before, next.from = f.session, before, int8(i)
			if total := before + estimate(n); total < limit {
				f.open.push(total, n)
			}
		}
	}
	if f.cells[end].session != f.session {
		return -1
	}
	return float32(f.cells[end].before) / stepCost
}

// trace returns the path found by findPath and what blocks it.
func (f *field) trace(from, to Vec2, blocked func(*Body)) []Vec2 {
	path := []Vec2{to}
	start := f.node(from)
	for at := f.node(to); at != start; {
		step := f.cells[at].from
		at -= pathDY[step]*f.width + pathDX[step]
		for _, b := range f.cells[at].bodies {
			blocked(b)
		}
		if at != start {
			path = append(path, Vec2{float32((at%f.width + f.left) * BlockSize), float32((at/f.width + f.top) * BlockSize)})
		}
	}
	path = append(path, from)
	slices.Reverse(path)
	return path
}

// smoothPath cuts corners of a path and turns it into a spline.
func smoothPath(path []Vec2) []Vec2 {
	if len(path) < 4 {
		return path
	}
	if len(path) > 4 {
		mid := []Vec2{path[0]}
		for i := range len(path) - 1 {
			mid = append(mid, path[i].Add(path[i+1]).Mul(0.5))
		}
		path = append(mid, path[len(path)-1])
	}
	out := []Vec2{path[0], path[1]}
	for i := range len(path) - 3 {
		p := path[i : i+4]
		for k := 1; k < 4; k++ {
			s := float32(k) / 4
			s2, s3 := s*s, s*s*s
			v := p[0].Mul(2*s2 - s3 - s).Add(p[1].Mul(3*s3 - 5*s2 + 2)).Add(p[2].Mul(4*s2 - 3*s3 + s)).Add(p[3].Mul(s3 - s2))
			out = append(out, v.Mul(0.5))
		}
		out = append(out, p[2])
	}
	return append(out, path[len(path)-1])
}

// nearPath returns the index of the path node nearest to p, the projection of
// p to the path and its offset from the node, positive when it is behind.
func nearPath(path []Vec2, p Vec2) (index int, projection Vec2, offset float32) {
	nearest := float32(math.MaxFloat32)
	for i, node := range path {
		if d := node.Sub(p).Sqr(); d <= nearest {
			index, nearest = i, d
		}
	}
	node := path[index]
	dev := p.Sub(node)
	along := func(i int) (length float32, d Vec2) {
		if i < 0 || i >= len(path) {
			return -1, Vec2{}
		}
		dir := path[i].Sub(node)
		dot, sqr := dir.Dot(dev), dir.Sqr()
		if sqr == 0 {
			return -1, Vec2{}
		}
		return dot / sqrt(sqr), dir.Mul(dot / sqr)
	}
	prev, prevD := along(index - 1)
	next, nextD := along(index + 1)
	switch {
	case prev > 0 && prev > next:
		return index, node.Add(prevD), prevD.Len()
	case next > 0 && next > prev:
		return index, node.Add(nextD), -nextD.Len()
	}
	return index, node, 0
}
