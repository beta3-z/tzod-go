package client

import (
	"testing"

	"tzod/internal/sim"
)

const lookW, lookH = 1000, 600

func (l *lookout) hold(x, y float32, strength, ticks int) {
	for range ticks {
		l.step(x, y, lookW, lookH, strength)
	}
}

func TestLookAhead(t *testing.T) {
	for name, c := range map[string]struct {
		x, y     float32
		strength int
		want     sim.Vec2
	}{
		"center":             {500, 300, 100, sim.Vec2{}},
		"close to the edge":  {985, 300, 100, sim.Vec2{}},
		"right edge":         {999, 300, 100, sim.Vec2{X: 340}},
		"left edge":          {0, 300, 100, sim.Vec2{X: -340}},
		"corner":             {999, 599, 50, sim.Vec2{X: 170, Y: 102}},
		"outside the window": {5000, -900, 50, sim.Vec2{X: 170, Y: -102}},
		"switched off":       {999, 599, 0, sim.Vec2{}},
	} {
		var l lookout
		l.hold(c.x, c.y, c.strength, 5*sim.TickRate)
		if l.shift.Sub(c.want).Len() > 1 {
			t.Errorf("%s: %v, want %v", name, l.shift, c.want)
		}
	}
}

func TestShortTouchOfTheEdgeDoesNotMoveTheCamera(t *testing.T) {
	var l lookout
	for range 10 {
		l.hold(999, 300, 100, lookDelay)
		l.hold(900, 300, 100, 1)
	}
	if l.shift != (sim.Vec2{}) {
		t.Errorf("the camera has moved by %v", l.shift)
	}
}

func TestCameraReturnsAtOnce(t *testing.T) {
	var l lookout
	l.hold(999, 599, 100, 5*sim.TickRate)
	l.hold(990, 599, 100, 1)
	if l.shift.X >= 339.5 || l.shift.Y < 203 {
		t.Errorf("right after leaving the right edge: %v", l.shift)
	}
	for before := l.shift.X; l.shift.X > 1; before = l.shift.X {
		if l.hold(990, 599, 100, 1); l.shift.X >= before {
			t.Fatalf("the camera stops at %v", l.shift.X)
		}
	}
	l.hold(990, 599, 100, sim.TickRate)
	if l.shift.X < -1 || l.shift.X > 1 {
		t.Errorf("the camera is still %v away", l.shift.X)
	}
}

func TestCameraMovesSoftly(t *testing.T) {
	var l lookout
	l.hold(999, 300, 100, lookDelay)
	var before, speed float32
	for i := range 3 * sim.TickRate {
		l.hold(999, 300, 100, 1)
		now := l.shift.X - before
		if now < -0.01 || max(now-speed, speed-now) > 2 || now > 12 {
			t.Fatalf("tick %d: step %v after %v", i, now, speed)
		}
		if i == sim.TickRate/2 && (l.shift.X < 100 || l.shift.X > 300) {
			t.Errorf("shift %v after half a second", l.shift.X)
		}
		before, speed = l.shift.X, now
	}
	if before < 339 {
		t.Errorf("the camera has not arrived: %v", before)
	}
}

func TestLookingAheadAtTheEdgesOfTheMap(t *testing.T) {
	const w, h = 400, 300
	const farX, farY = 0.34 * w, 0.34 * h
	g, _ := predictedGame(t)
	left, right, top, bottom := g.left, g.right-w, g.top, g.bottom-h
	middle := sim.Vec2{X: (g.left + g.right) / 2, Y: (g.top + g.bottom) / 2}
	for name, c := range map[string]struct{ tank, cursor, want sim.Vec2 }{
		"middle, to the right":   {middle, sim.Vec2{X: w, Y: 150}, sim.Vec2{X: middle.X - w/2 + farX, Y: middle.Y - h/2}},
		"right edge, back":       {sim.Vec2{X: g.right - 30, Y: middle.Y}, sim.Vec2{X: 0, Y: 150}, sim.Vec2{X: right - farX, Y: middle.Y - h/2}},
		"left edge, back":        {sim.Vec2{X: g.left + 30, Y: middle.Y}, sim.Vec2{X: w, Y: 150}, sim.Vec2{X: left + farX, Y: middle.Y - h/2}},
		"bottom edge, up":        {sim.Vec2{X: middle.X, Y: g.bottom - 30}, sim.Vec2{X: 200, Y: 0}, sim.Vec2{X: middle.X - w/2, Y: bottom - farY}},
		"corner, out of the map": {sim.Vec2{X: g.left + 30, Y: g.top + 30}, sim.Vec2{}, sim.Vec2{X: left, Y: top}},
	} {
		g.camera, g.ahead = c.tank, lookout{}
		for range 5 * sim.TickRate {
			g.look(c.cursor.X, c.cursor.Y, w, h, 100)
		}
		if got := g.view(w, h); got.Sub(c.want).Len() > 2 {
			t.Errorf("%s: the view is at %v, want %v", name, got, c.want)
		}
	}
}

func TestCameraLeavesTheEdgeOfTheMapAtOnce(t *testing.T) {
	const w, h = 400, 300
	g, _ := predictedGame(t)
	g.camera = sim.Vec2{X: g.right - w/2 - 20, Y: (g.top + g.bottom) / 2}
	for range 5 * sim.TickRate {
		g.look(w, 150, w, h, 100)
	}
	if at := g.view(w, h).X; at != g.right-w {
		t.Fatalf("the view is at %v", at)
	}
	for range 10 {
		g.look(w-50, 150, w, h, 100)
	}
	if at := g.view(w, h).X; at > g.right-w-3 {
		t.Errorf("the camera waits at the edge of the map: %v", at)
	}
}
