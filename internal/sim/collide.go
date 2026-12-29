package sim

import "math"

// overlap describes how a rectangle penetrates a body.
type overlap struct {
	point  Vec2
	normal Vec2 // points from the body to the rectangle
	depth  float32
}

// Directions to the remaining half of a wall with a cut corner, by Corner-1.
var cornerDiagonals = [4]Vec2{
	{-math.Sqrt2 / 2, -math.Sqrt2 / 2},
	{math.Sqrt2 / 2, -math.Sqrt2 / 2},
	{math.Sqrt2 / 2, math.Sqrt2 / 2},
	{-math.Sqrt2 / 2, math.Sqrt2 / 2},
}

// Vertex of rectVertices that disappears with the given Corner-1.
var cornerVertex = [4]int{0, 2, 3, 1}

// rectVertices returns rectangle vertices relative to its center.
func rectVertices(half, dir Vec2) [4]Vec2 {
	x := dir.Mul(half.X)
	y := Vec2{-dir.Y, dir.X}.Mul(half.Y)
	return [4]Vec2{x.Add(y), x.Sub(y), y.Sub(x), x.Add(y).Neg()}
}

// intersectRect tests the body against a rectangle using separating axes.
// half.X is measured along dir.
func (b *Body) intersectRect(half, center, dir Vec2) (overlap, bool) {
	const parallel = 1e-3

	delta := b.Pos.Sub(center)
	projL := abs(dir.Dot(b.Dir))
	projW := abs(dir.Cross(b.Dir))

	// Axes of the body.
	bodyCross := delta.Cross(b.Dir)
	depthBodyW := b.halfWidth + projW*half.X + projL*half.Y - abs(bodyCross)
	if depthBodyW < 0 {
		return overlap{}, false
	}
	bodyDot := delta.Dot(b.Dir)
	depthBodyL := b.halfLength + projL*half.X + projW*half.Y - abs(bodyDot)
	if depthBodyL < 0 {
		return overlap{}, false
	}

	// Extents of the body along the rectangle axes.
	extentW := projL*b.halfWidth + projW*b.halfLength
	extentL := projW*b.halfWidth + projL*b.halfLength
	deltaW, deltaL := delta, delta

	edgeToEdge := projL < parallel || projW < parallel
	var diagonal Vec2
	var depthDiagonal float32
	if b.Corner != 0 {
		diagonal = cornerDiagonals[b.Corner-1].Rotate(b.Dir)
		halfDiag := sqrt(b.halfWidth*b.halfWidth + b.halfLength*b.halfLength)
		projLd := abs(dir.Dot(diagonal))
		projWd := abs(dir.Cross(diagonal))
		depthDiagonal = halfDiag/2 + projLd*half.X + projWd*half.Y - abs(delta.Dot(diagonal)+halfDiag/2)
		if depthDiagonal < 0 {
			return overlap{}, false
		}

		// A triangle is shorter than its box and its middle is shifted.
		full := extentW
		extentW = max(projL*b.halfWidth, projW*b.halfLength, projLd*halfDiag)
		deltaW = delta.Add(diagonal.Mul(full - extentW))
		full = extentL
		extentL = max(projW*b.halfWidth, projL*b.halfLength, projWd*halfDiag)
		deltaL = delta.Add(diagonal.Mul(full - extentL))

		edgeToEdge = edgeToEdge || projLd < parallel || projWd < parallel
	}

	// Axes of the rectangle.
	depthRectW := half.Y + extentW - abs(deltaW.Cross(dir))
	if depthRectW < 0 {
		return overlap{}, false
	}
	depthRectL := half.X + extentL - abs(deltaL.Dot(dir))
	if depthRectL < 0 {
		return overlap{}, false
	}

	// The axis with the smallest penetration gives the normal.
	o := overlap{depth: depthRectW, normal: dir.Perp().Mul(-sign(delta.Cross(dir)))}
	bodyVertices := true
	if depthRectL < o.depth {
		o.depth, o.normal = depthRectL, dir.Mul(-sign(delta.Dot(dir)))
	}
	if depthBodyW < o.depth {
		o.depth, o.normal, bodyVertices = depthBodyW, b.Dir.Perp().Mul(-sign(bodyCross)), false
	}
	if depthBodyL < o.depth {
		o.depth, o.normal, bodyVertices = depthBodyL, b.Dir.Mul(-sign(bodyDot)), false
	}
	if b.Corner != 0 && depthDiagonal < o.depth {
		o.depth, o.normal, bodyVertices = depthDiagonal, diagonal.Neg(), false
	}

	if bodyVertices {
		skip := -1
		if b.Corner != 0 {
			skip = cornerVertex[b.Corner-1]
		}
		vs := rectVertices(Vec2{b.halfLength, b.halfWidth}, b.Dir)
		o.point = b.Pos.Add(deepest(vs, skip, o.normal.Neg(), edgeToEdge))
	} else {
		o.point = center.Add(deepest(rectVertices(half, dir), -1, o.normal, edgeToEdge))
	}
	return o, true
}

// deepest returns the vertex that lies farthest against the normal. When edges
// touch along their length it returns the middle between two such vertices.
func deepest(vs [4]Vec2, skip int, normal Vec2, edgeToEdge bool) Vec2 {
	find := func(skip1, skip2 int) int {
		best, bestDot := -1, float32(math.MaxFloat32)
		for i, v := range vs {
			if i == skip1 || i == skip2 {
				continue
			}
			if d := normal.Dot(v); d < bestDot {
				best, bestDot = i, d
			}
		}
		return best
	}
	first := find(skip, -1)
	if !edgeToEdge {
		return vs[first]
	}
	return vs[first].Add(vs[find(skip, first)]).Mul(0.5)
}
