package client

import (
	"github.com/hajimehoshi/ebiten/v2"

	"tzod/internal/sim"
)

const (
	usualLook = 50
	lookDelay = (97*sim.TickRate + 500) / 1000
)

type lookSide struct {
	side, wish float32
	held       int
}

func (l *lookSide) step(at, size float32) {
	const edge = 6
	var wish float32
	switch {
	case at < edge:
		wish = -1
	case at >= size-edge:
		wish = 1
	}
	if wish != l.wish {
		l.side, l.wish, l.held = 0, wish, 0
	}
	if l.held++; l.held > lookDelay {
		l.side = wish
	}
}

type lookout struct {
	x, y         lookSide
	shift, speed sim.Vec2
}

func (l *lookout) step(x, y, w, h float32, strength int) {
	const farthest = 0.34
	l.x.step(x, w)
	l.y.step(y, h)
	far := farthest * float32(strength) / 100
	l.shift.X, l.speed.X = follow(l.shift.X, l.speed.X, l.x.side*w*far)
	l.shift.Y, l.speed.Y = follow(l.shift.Y, l.speed.Y, l.y.side*h*far)
}

func follow(at, speed, to float32) (float32, float32) {
	const away, back = 4, 8
	var pull float32 = away
	if to == 0 {
		pull = back
	}
	speed += (pull*pull*(to-at) - 2*pull*speed) * sim.Step
	return at + speed*sim.Step, speed
}

func (l *lookout) keep(shift sim.Vec2) {
	if shift.X != l.shift.X {
		l.shift.X, l.speed.X = shift.X, 0
	}
	if shift.Y != l.shift.Y {
		l.shift.Y, l.speed.Y = shift.Y, 0
	}
}

func (g *game) look(x, y, w, h float32, strength int) {
	g.ahead.step(x, y, w, h, strength)
	from := g.aroundTank(w, h)
	room := func(at, size, lo, hi, shift float32) float32 {
		return max(min(0, lo-at), min(max(0, hi-size-at), shift))
	}
	g.ahead.keep(sim.Vec2{
		X: room(from.X, w, g.left, g.right, g.ahead.shift.X),
		Y: room(from.Y, h, g.top, g.bottom, g.ahead.shift.Y),
	})
}

func (a *app) lookAround() {
	x, y := ebiten.CursorPosition()
	a.mouseSeen = a.mouseSeen || x != 0 || y != 0
	switch {
	case a.set.AimKeys || a.opt.Demo:
		a.game.ahead = lookout{}
	case a.aiming() && a.mouseSeen:
		a.game.look(float32(x), float32(y), float32(a.size[0]), float32(a.size[1]), a.set.Look)
	}
}
