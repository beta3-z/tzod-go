package client

import "tzod/internal/sim"

type crateView struct {
	predicted bool
	state     sim.BodyState
	touched   uint64
	slip      sim.Vec2
	swing     float32
}

func (v *crateView) shown(base sim.BodyState) sim.BodyState {
	if v.predicted {
		base.Pos, base.Dir = v.state.Pos, v.state.Dir
	}
	base.Pos, base.Dir = base.Pos.Add(v.slip), base.Dir.Rotate(sim.Direction(v.swing))
	return base
}

func (v *crateView) keep(shown, base sim.BodyState) {
	const teleport = 64
	v.slip, v.swing = sim.Vec2{}, 0
	now := v.shown(base)
	if slip := shown.Pos.Sub(now.Pos); slip.Len() < teleport {
		v.slip, v.swing = slip, mixAngle(0, shown.Dir.Angle()-now.Dir.Angle(), 1)
	}
}

func (v *crateView) settle(k float32) { v.slip, v.swing = v.slip.Mul(k), v.swing*k }

func (v *crateView) settled() bool {
	return v.slip.Len() < 0.1 && abs(v.swing) < 0.01
}

func (g *game) cratesNow() map[uint32]sim.BodyState {
	shown := map[uint32]sim.BodyState{}
	for id := range g.crates {
		shown[id] = g.bodyNow(g.bodies[id])
	}
	return shown
}

func (g *game) keepCrates(shown map[uint32]sim.BodyState) {
	for id, at := range shown {
		g.crates[id].keep(at, g.between(g.bodies[id]))
	}
}

func (g *game) predictCrates() {
	for id, tick := range g.predictor.Pushed() {
		body, known := g.bodies[id]
		if !known || float64(tick) <= g.tick {
			continue
		}
		v := g.crates[id]
		if v == nil {
			v = &crateView{}
			g.crates[id] = v
		}
		v.touched = tick
		if state, ok := g.predictor.Body(id); ok && !v.predicted {
			base := g.between(body)
			shown := v.shown(base)
			v.predicted, v.state = true, state
			v.keep(shown, base)
		}
	}
	for id, v := range g.crates {
		if state, ok := g.predictor.Body(id); ok {
			v.state = state
		}
	}
}

func (g *game) releaseCrates() {
	const near, nearTurn, longest = 1, 0.03, sim.TickRate
	for id, v := range g.crates {
		base := g.between(g.bodies[id])
		if _, exists := g.predictor.Body(id); v.predicted && exists && g.tick > float64(v.touched) {
			shown := v.shown(base)
			turned := mixAngle(0, shown.Dir.Angle()-base.Dir.Angle(), 1)
			if shown.Pos.Sub(base.Pos).Len() < near && abs(turned) < nearTurn || g.tick > float64(v.touched+longest) {
				v.predicted = false
				v.keep(shown, base)
			}
		}
		if !v.predicted && v.settled() {
			delete(g.crates, id)
		}
	}
}

func (g *game) whereBroke(r sim.Removed) sim.Removed {
	if v := g.crates[r.ID]; v != nil {
		r.Pos = v.shown(sim.BodyState{Pos: r.Pos}).Pos
	}
	return r
}

func (g *game) between(s sim.BodyState) sim.BodyState {
	n, k := g.next()
	if n == nil {
		return s
	}
	for i := range n.Bodies {
		if b := &n.Bodies[i]; b.ID == s.ID {
			s.Pos = mix(s.Pos, b.Pos, k)
			if dir := mix(s.Dir, b.Dir, k).Norm(); dir != (sim.Vec2{}) {
				s.Dir = dir
			}
			s.Aim = mixAngle(s.Aim, b.Aim, k)
			s.Charge += (b.Charge - s.Charge) * k
			break
		}
	}
	return s
}

const crateDamages = 3

func crateDamage(s sim.BodyState) int {
	if s.HealthMax <= 0 || s.Health >= s.HealthMax {
		return -1
	}
	return min(crateDamages-1, int((1-max(0, s.Health)/s.HealthMax)*crateDamages))
}
