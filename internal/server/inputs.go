package server

import (
	"slices"

	"tzod/internal/protocol"
	"tzod/internal/sim"
)

const (
	maxInputs     = 4
	unneededAfter = sim.TickRate
)

type waitingInput struct {
	newest                 protocol.Input
	attack, pickup, reload bool
}

func (w waitingInput) merge(next waitingInput) waitingInput {
	next.attack = next.attack || w.attack
	next.pickup = next.pickup || w.pickup
	next.reload = next.reload || w.reload
	return next
}

func (w waitingInput) input() protocol.Input {
	in := w.newest
	in.Control.Attack, in.Control.Pickup, in.Control.Reload = w.attack, w.pickup, w.reload
	return in
}

type InputQueue struct {
	waiting  []waitingInput
	added    uint32
	applied  protocol.Input
	unneeded int
}

func (q *InputQueue) Add(in protocol.Input) {
	if in.Seq <= q.added {
		return
	}
	q.added = in.Seq
	q.waiting = append(q.waiting, waitingInput{newest: in, attack: in.Control.Attack, pickup: in.Control.Pickup, reload: in.Control.Reload})
	if len(q.waiting) > maxInputs {
		q.mergeOldest()
	}
}

func (q *InputQueue) Next() protocol.Input {
	if len(q.waiting) == 0 {
		q.unneeded = 0
		return q.applied
	}
	if len(q.waiting) == 1 {
		q.unneeded = 0
	} else if q.unneeded++; q.unneeded == unneededAfter {
		q.unneeded = 0
		q.mergeOldest()
	}
	next := q.waiting[0]
	q.waiting = slices.Delete(q.waiting, 0, 1)
	q.applied = next.newest
	return next.input()
}

func (q *InputQueue) DropControls() {
	if n := len(q.waiting); n > 0 {
		q.applied = q.waiting[n-1].newest
	}
	q.applied.Control = sim.Control{}
	q.waiting, q.unneeded = nil, 0
}

func (q *InputQueue) mergeOldest() {
	q.waiting[1] = q.waiting[0].merge(q.waiting[1])
	q.waiting = slices.Delete(q.waiting, 0, 1)
}
