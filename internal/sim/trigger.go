package sim

import "slices"

// Trigger runs scripts when a tank enters or leaves its area.
type Trigger struct {
	ID          uint32
	Name        string
	Pos         Vec2
	Radius      float32 // in blocks
	RadiusDelta float32 // is added while a tank is inside
	Team        int
	Active      bool
	OnlyVisible bool
	OnlyHuman   bool
	OnEnter     string
	OnLeave     string

	tank   *Body
	inside bool
	dead   bool
}

func (t *Trigger) gone() bool { return t.dead }

func (t *Trigger) step(w *World, _ float32) {
	if t.inside {
		if t.tank.dead || !t.Active || !t.holds(w, t.tank) {
			t.tank, t.inside = nil, false
			w.listener.OnLeave(t)
		}
		return
	}
	if !t.Active {
		return
	}
	nearest := t.Radius * t.Radius * BlockSize * BlockSize
	for _, b := range slices.Backward(w.tanks) {
		p := b.tank.player
		if b.dead || t.OnlyHuman && p.IsBot() || t.Team != 0 && p.Team != t.Team {
			continue
		}
		if d := t.Pos.Sub(b.Pos).Sqr(); d < nearest && t.sees(w, b, d) {
			t.tank, nearest = b, d
		}
	}
	if t.tank != nil {
		t.inside = true
		w.listener.OnEnter(t, t.tank)
	}
}

func (t *Trigger) holds(w *World, b *Body) bool {
	d := t.Pos.Sub(b.Pos).Sqr()
	r := (t.Radius + t.RadiusDelta) * BlockSize
	return d <= r*r && t.sees(w, b, d)
}

func (t *Trigger) sees(w *World, b *Body, distSqr float32) bool {
	if r := b.radius(); !t.OnlyVisible || distSqr <= r*r {
		return true
	}
	seen, _, _ := w.traceNearest(nil, t.Pos, b.Pos.Sub(t.Pos))
	return seen == b
}
