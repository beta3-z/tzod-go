package sim

import (
	"cmp"
	"slices"
)

const epsilon = 1.1920929e-07 // of float32

// crossing describes how a segment goes through a body. Enter and exit are
// fractions of the segment: -0.5 is its beginning, 0.5 is its end.
type crossing struct {
	body        *Body
	normal      Vec2
	enter, exit float32
}

func ratio(a, b float32) float32 {
	if b > epsilon {
		return a / b
	}
	return 0
}

// intersectLine tests the body against a segment with the given center.
func (b *Body) intersectLine(center, line Vec2) (crossing, bool) {
	projL, projW := line.Dot(b.Dir), line.Cross(b.Dir)
	absL, absW := abs(projL), abs(projW)
	delta := b.Pos.Sub(center)
	dot, cross := delta.Dot(b.Dir), delta.Cross(b.Dir)

	if abs(dot) > absL/2+b.halfLength || abs(cross) > absW/2+b.halfWidth {
		return crossing{}, false
	}

	var diagonal Vec2
	var projD, dotD float32
	if b.Corner == 0 {
		if abs(delta.Cross(line)) > absL*b.halfWidth+absW*b.halfLength {
			return crossing{}, false
		}
	} else {
		diagonal = cornerDiagonals[b.Corner-1].Rotate(b.Dir)
		half := sqrt(b.halfWidth*b.halfWidth + b.halfLength*b.halfLength)
		projD, dotD = line.Dot(diagonal), delta.Dot(diagonal)
		if abs(dotD+half/2) > abs(projD)/2+half/2 {
			return crossing{}, false
		}
		sideW, sideL := absL*b.halfWidth, absW*b.halfLength
		extent := max(sideW, sideL, abs(projD)*half)
		length := line.Len()
		shift := diagonal.Mul(sideW + sideL - extent)
		if abs(delta.Mul(length).Add(shift).Cross(line)) > extent*length {
			return crossing{}, false
		}
	}

	c := crossing{body: b}
	absD := abs(projD)
	enterW, enterL := cross*sign(projW)-b.halfWidth, dot*sign(projL)-b.halfLength
	switch {
	case projD > 0 && dotD*absW > enterW*absD && dotD*absL > enterL*absD:
		c.enter, c.normal = dotD/absD, diagonal.Neg()
	case enterW*absL > enterL*absW:
		c.enter, c.normal = ratio(enterW, absW), b.Dir.Perp().Mul(-sign(projW))
	default:
		c.enter, c.normal = ratio(enterL, absL), b.Dir.Mul(-sign(projL))
	}
	exitW, exitL := cross*sign(projW)+b.halfWidth, dot*sign(projL)+b.halfLength
	switch {
	case projD < 0 && -dotD*absW < exitW*absD && -dotD*absL < exitL*absD:
		c.exit = -dotD / absD
	case exitW*absL < exitL*absW:
		c.exit = ratio(exitW, absW)
	default:
		c.exit = ratio(exitL, absL)
	}
	return c, true
}

// cellsAlong calls visit for every cell that may hold bodies touching the
// segment. It walks four interleaved grids, each with a doubled step.
func (w *World) cellsAlong(from, line Vec2, visit func(cell []*Body)) {
	begin, end := from.Mul(1.0/cellSize), from.Add(line).Mul(1.0/cellSize)
	delta := line.Mul(1.0 / cellSize)
	endX, endY := floorInt(end.X-0.5), floorInt(end.Y-0.5)
	stepX, stepY := 2*int(sign(delta.X)), 2*int(sign(delta.Y))
	p := delta.Y*(begin.X-0.5) - delta.X*(begin.Y-0.5)
	tx := p - delta.Y*float32(stepX)
	ty := p + delta.X*float32(stepY)

	less := func(a, b int) int {
		if a < b {
			return 1
		}
		return 0
	}
	intAbs := func(a int) int { return max(a, -a) }

	for i := range 4 {
		x := floorInt(begin.X-0.5) + i&1
		y := floorInt(begin.Y-0.5) + i>>1
		count := intAbs(x-endX-less(x, endX))/2 + intAbs(y-endY-less(y, endY))/2
		for ; count >= 0; count-- {
			cx, cy := x-w.cellLeft, y-w.cellTop
			if cx >= 0 && cx < w.cellCols && cy >= 0 && cy < w.cellRow {
				visit(w.cells[cy*w.cellCols+cx])
			}
			t := delta.X*float32(y) - delta.Y*float32(x)
			if abs(t+tx) < abs(t+ty) {
				x += stepX
			} else {
				y += stepY
			}
		}
	}
}

// traceNearest finds the first body on the segment. Water does not count.
func (w *World) traceNearest(ignore *Body, from, line Vec2) (body *Body, hit, normal Vec2) {
	rest := line
	center := from.Add(line.Mul(0.5))
	w.cellsAlong(from, line, func(cell []*Body) {
		for _, b := range slices.Backward(cell) {
			if b.Kind == KindWater || b == ignore {
				continue
			}
			if c, ok := b.intersectLine(center, rest); ok {
				body, normal = b, c.normal
				hit = center.Add(rest.Mul(c.enter))
				rest = rest.Mul(c.enter + 0.5)
				center = from.Add(rest.Mul(0.5))
			}
		}
	})
	return body, hit, normal
}

// traceAll finds all bodies on the segment in the order of crossing.
func (w *World) traceAll(from, line Vec2) []crossing {
	w.crossings = w.crossings[:0]
	center := from.Add(line.Mul(0.5))
	w.cellsAlong(from, line, func(cell []*Body) {
		for _, b := range slices.Backward(cell) {
			if b.Kind == KindWater {
				continue
			}
			if c, ok := b.intersectLine(center, line); ok {
				w.crossings = append(w.crossings, c)
			}
		}
	})
	if len(w.crossings) == 0 {
		return nil
	}
	found := slices.Clone(w.crossings)
	slices.SortStableFunc(found, func(a, b crossing) int { return cmp.Compare(a.enter, b.enter) })
	return found
}

// outstrip returns where to aim to hit a moving target. It reports false when
// the target stands still or is too fast.
func (w *World) outstrip(from Vec2, speed float32, target, velocity Vec2) (Vec2, bool) {
	vt := velocity.Len()
	if vt >= speed || vt < 1e-7 {
		return target, false
	}
	dir := Vec2{velocity.X / vt, velocity.Y / vt}
	d := target.Sub(from)
	x := d.X*dir.X + d.Y*dir.Y
	y := d.Y*dir.X - d.X*dir.Y
	k := speed*speed - vt*vt
	fx := x + vt*(x*vt+sqrt(x*x*speed*speed+y*y*k))/k
	return w.clamp(from.Add(Vec2{fx*dir.X - y*dir.Y, fx*dir.Y + y*dir.X})), true
}

func (w *World) clamp(p Vec2) Vec2 {
	return Vec2{max(w.left, min(p.X, w.right)), max(w.top, min(p.Y, w.bottom))}
}
