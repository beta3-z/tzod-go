package client

import (
	"math"
	"slices"

	"tzod/internal/sim"
)

const (
	snapshotInterval = 2
	delayReserve     = 1
	leastDelay       = snapshotInterval + delayReserve
	mostDelay        = 12
	delayGrowth      = 0.5
	delayShrink      = 3.0 / sim.TickRate
)

type arrival struct {
	tick  uint64
	frame int64
	late  float64
}

type displayDelay struct {
	ticks    float64
	arrivals []arrival
}

func (d *displayDelay) arrived(tick uint64, clock float64) {
	const remembered, recovery = 4 * sim.TickRate, sim.TickRate / 2
	now := arrival{tick: tick, frame: int64(math.Round(clock * sim.TickRate))}
	d.arrivals = slices.DeleteFunc(d.arrivals, func(a arrival) bool { return a.tick+remembered < tick })
	for i := range d.arrivals {
		if a := &d.arrivals[i]; a.tick+recovery >= tick {
			a.late = max(a.late, float64(tick-a.tick)-float64(now.frame-a.frame))
		}
	}
	d.arrivals = append(d.arrivals, now)
}

func (d *displayDelay) wanted() float64 {
	var stall arrival
	for _, a := range d.arrivals {
		if a.late > stall.late {
			stall = a
		}
	}
	var worst, sum, count float64
	for _, a := range d.arrivals {
		if stall.late > 0 && a.frame == stall.frame {
			continue
		}
		worst = max(worst, a.late)
		sum += a.late
		count++
	}
	return min(mostDelay, leastDelay+worst-sum/max(1, count))
}

func (d *displayDelay) next() float64 {
	d.ticks += max(-delayShrink, min(delayGrowth, d.wanted()-d.ticks))
	return d.ticks
}
