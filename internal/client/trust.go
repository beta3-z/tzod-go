package client

import (
	"errors"

	"tzod/internal/protocol"
	"tzod/internal/sim"
)

var errNonsense = errors.New("the server sent impossible numbers")

// possible reports whether a point can be in the game. Anyone can run a
// server, and with huge coordinates the client would draw forever.
func (g *game) possible(p sim.Vec2) bool {
	const far = 1 << 14
	return p.X > g.left-far && p.X < g.right+far && p.Y > g.top-far && p.Y < g.bottom+far
}

// checkTick refuses times that are too large to count seconds from them.
func checkTick(tick uint64) error {
	if tick > 1<<40 { // it takes centuries
		return errNonsense
	}
	return nil
}

func (g *game) checkBodies(list []sim.BodyState) error {
	for _, b := range list {
		if !g.possible(b.Pos) || !(abs(b.Dir.X) < 2) || !(abs(b.Dir.Y) < 2) {
			return errNonsense
		}
		const slowest = 60 // seconds, no weapon reloads so long
		if !(b.Reload >= 0 && b.Reload <= slowest) {
			return errNonsense
		}
	}
	return nil
}

func (g *game) checkItems(list []sim.ItemState) error {
	for _, i := range list {
		if i.Visible && !g.possible(i.Pos) {
			return errNonsense
		}
	}
	return nil
}

func (g *game) check(s *protocol.Snapshot) error {
	for _, p := range s.Projectiles {
		if !g.possible(p.Pos) || !(p.Velocity.Len() < 1<<14) || !(p.KindState >= 0 && p.KindState <= 1<<32) {
			return errNonsense
		}
	}
	for _, r := range s.Removed {
		if !g.possible(r.Pos) {
			return errNonsense
		}
	}
	for _, e := range s.Events {
		// Dir is the other end of a ray for some events.
		if (e.Pos != sim.Vec2{} && !g.possible(e.Pos)) || !(e.Dir.Len() < 1<<17) {
			return errNonsense
		}
	}
	return errors.Join(checkTick(s.Tick), g.checkBodies(s.Bodies), g.checkItems(s.Items))
}
