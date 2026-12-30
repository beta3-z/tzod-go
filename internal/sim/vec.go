package sim

import "math"

const twoPi = 6.283185

type Vec2 struct{ X, Y float32 }

func (a Vec2) Add(b Vec2) Vec2      { return Vec2{a.X + b.X, a.Y + b.Y} }
func (a Vec2) Sub(b Vec2) Vec2      { return Vec2{a.X - b.X, a.Y - b.Y} }
func (a Vec2) Mul(k float32) Vec2   { return Vec2{a.X * k, a.Y * k} }
func (a Vec2) Neg() Vec2            { return Vec2{-a.X, -a.Y} }
func (a Vec2) Dot(b Vec2) float32   { return a.X*b.X + a.Y*b.Y }
func (a Vec2) Cross(b Vec2) float32 { return a.X*b.Y - a.Y*b.X }
func (a Vec2) Sqr() float32         { return a.X*a.X + a.Y*a.Y }
func (a Vec2) Len() float32         { return sqrt(a.Sqr()) }

func (a Vec2) Perp() Vec2 { return Vec2{a.Y, -a.X} }

func (a Vec2) Rotate(dir Vec2) Vec2 {
	return Vec2{a.X*dir.X - a.Y*dir.Y, a.Y*dir.X + a.X*dir.Y}
}

func (a Vec2) Norm() Vec2 {
	l := a.Len()
	if l < 1e-7 {
		return Vec2{}
	}
	return Vec2{a.X / l, a.Y / l}
}

func (a Vec2) Angle() float32 {
	r := float32(math.Atan2(float64(a.Y), float64(a.X)))
	if r < 0 {
		r += twoPi
	}
	return r
}

func Direction(angle float32) Vec2 {
	s, c := math.Sincos(float64(angle))
	return Vec2{float32(c), float32(s)}
}

func (a Vec2) finite() bool { return finite(a.X) && finite(a.Y) }

func finite(x float32) bool  { return x-x == 0 }
func sqrt(x float32) float32 { return float32(math.Sqrt(float64(x))) }
func abs(x float32) float32  { return float32(math.Abs(float64(x))) }
func exp(x float32) float32  { return float32(math.Exp(float64(x))) }
func log(x float32) float32  { return float32(math.Log(float64(x))) }
func floorInt(x float32) int { return int(math.Floor(float64(x))) }
func sign(x float32) float32 {
	if x > 0 {
		return 1
	}
	return -1
}
