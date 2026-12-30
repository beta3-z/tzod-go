package client

import (
	"context"
	"errors"
	"math/rand/v2"
	"time"

	"tzod/internal/sim"
)

const (
	inputsApart    = time.Second / sim.TickRate
	snapshotsApart = snapshotInterval * time.Second / sim.TickRate
	mostLoss       = 50
)

type Network struct {
	Lag         time.Duration
	Jitter      time.Duration
	LossPercent float64
}

func (n Network) check() error {
	if n.Lag < 0 || n.Jitter < 0 || !(n.LossPercent >= 0 && n.LossPercent <= mostLoss) {
		return errors.New("the delays of the network cannot be negative, its loss is from 0 to 50 percent")
	}
	return nil
}

type road struct {
	Network
	apart   time.Duration
	rnd     *rand.Rand
	inBurst bool
	last    time.Time
}

func newRoad(n Network, apart time.Duration, seed uint64) *road {
	return &road{Network: n, apart: apart, rnd: rand.New(rand.NewPCG(seed, 1))}
}

func (r *road) arrival(sent time.Time) time.Time {
	at := sent.Add(r.Lag/2 + r.jitter() + r.resending())
	if at.Before(r.last) {
		at = r.last
	}
	r.last = at
	return at
}

func (r *road) jitter() time.Duration {
	const usualPart = 1.0 / 3
	return time.Duration(min(1, r.rnd.ExpFloat64()*usualPart) * float64(r.Jitter))
}

func (r *road) lost() bool {
	const burstLength, burstLoss = 6, 0.5
	loss := r.LossPercent / 100
	if r.inBurst {
		r.inBurst = r.rnd.Float64() >= 1.0/burstLength
	} else {
		r.inBurst = r.rnd.Float64() < loss/(1-loss)/burstLength
	}
	if r.inBurst {
		return r.rnd.Float64() < burstLoss
	}
	return r.rnd.Float64() < loss/2/(1-loss)
}

func (r *road) resending() time.Duration {
	const (
		repliesToNotice = 3
		leastTimeout    = 200 * time.Millisecond
		longest         = 3 * time.Second
	)
	if !r.lost() {
		return 0
	}
	wait := r.Lag + repliesToNotice*r.apart
	for timeout := max(leastTimeout, 2*r.Lag); wait < longest && r.lost(); timeout *= 2 {
		wait += timeout
	}
	return min(wait, longest)
}

type late[T any] struct {
	x  T
	at time.Time
}

func deliver[T any](ctx context.Context, from <-chan late[T], take func(T) bool) {
	for {
		select {
		case <-ctx.Done():
			return
		case d, ok := <-from:
			if !ok {
				return
			}
			time.Sleep(time.Until(d.at))
			if !take(d.x) {
				return
			}
		}
	}
}
