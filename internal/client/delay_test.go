package client

import (
	"math"
	"testing"

	"tzod/internal/protocol"
	"tzod/internal/sim"
)

type delayRun struct {
	arrive func(tick int) int
	sent   func(tick int) bool
	fixed  bool
}

type delayFrame struct {
	delay, behind, speed float64
	frozen               bool
}

func (r delayRun) play(t *testing.T, frames int) []delayFrame {
	t.Helper()
	const start = 100
	g, _ := predictedGame(t)
	var network delayed[*protocol.Snapshot]
	var list []delayFrame
	tick := start
	for now := range frames {
		if r.sent == nil || r.sent(now) {
			tick++
			if tick%snapshotInterval == 0 {
				network.put(&protocol.Snapshot{Tick: uint64(tick)}, now+r.arrive(now))
			}
		}
		for s, ok := network.take(now); ok; s, ok = network.take(now) {
			g.receive(s)
		}
		if r.fixed {
			g.delay = displayDelay{ticks: 4 + delayShrink}
		}
		was := g.tick
		g.step()
		if g.tick < was {
			t.Fatalf("frame %d: the time goes back from %v to %v", now, was, g.tick)
		}
		list = append(list, delayFrame{
			delay: g.delay.ticks, behind: float64(tick) - g.tick, speed: g.tick - was,
			frozen: len(g.queue) == 0,
		})
	}
	return list
}

func summary(list []delayFrame) (frozen, delay, behind float64) {
	for _, f := range list {
		if f.frozen {
			frozen++
		}
		delay += f.delay
		behind += f.behind
	}
	n := float64(len(list))
	return 100 * frozen / n, delay / n, behind / n
}

func compareDelays(t *testing.T, name string, make func() delayRun, frames, from, to int) (list []delayFrame) {
	t.Helper()
	for _, fixed := range []bool{true, false} {
		r := make()
		r.fixed = fixed
		list = r.play(t, frames)
		frozen, delay, behind := summary(list[from:to])
		t.Logf("%s, fixed %v: %.2f%% of frames are frozen, delay %.2f, %.2f ticks behind the server", name, fixed, frozen, delay, behind)
	}
	return list
}

func steady(int) int { return 5 }

func TestDelayOnNetworks(t *testing.T) {
	const frames, settled = 60 * sim.TickRate, 5 * sim.TickRate
	random := func(seed uint64, least, most int) func(int) int {
		next := jitter(seed, least, most)
		return func(int) int { return next() }
	}
	for _, c := range []struct {
		name                  string
		arrive                func(seed uint64) func(int) int
		mostFrozen, mostDelay float64
	}{
		{"steady", func(uint64) func(int) int { return steady }, 0, 3},
		{"between frames", func(seed uint64) func(int) int { return random(seed, 5, 6) }, 0, 4},
		{"jitter 0-6", func(seed uint64) func(int) int { return random(seed, 0, 6) }, 0.5, 8},
		{"jitter 0-12", func(seed uint64) func(int) int { return random(seed, 0, 12) }, 1, 12},
	} {
		for seed := range uint64(5) {
			list := compareDelays(t, c.name, func() delayRun { return delayRun{arrive: c.arrive(seed)} }, frames, settled, frames)
			frozen, delay, _ := summary(list[settled:])
			if frozen > c.mostFrozen || delay > c.mostDelay {
				t.Errorf("%s, seed %d: %.2f%% of frames are frozen with a delay of %.2f", c.name, seed, frozen, delay)
			}
			for i, f := range list {
				if !f.frozen && math.Abs(f.speed-1) > 0.2501 {
					t.Fatalf("%s, seed %d, frame %d: the time moves by %.2f ticks", c.name, seed, i, f.speed)
				}
			}
		}
	}
}

func TestDelayGrowsAndShrinks(t *testing.T) {
	const from, to, frames = 10 * sim.TickRate, 20 * sim.TickRate, 40 * sim.TickRate
	for seed := range uint64(5) {
		list := compareDelays(t, "jitter for 10 s", func() delayRun {
			next := jitter(seed, 0, 6)
			return delayRun{arrive: func(now int) int {
				if now >= from && now < to {
					return next()
				}
				return 0
			}}
		}, frames, from, to)
		if frozen, _, _ := summary(list[from:to]); frozen > 1 {
			t.Errorf("seed %d: %.2f%% of frames are frozen from the start of the jitter", seed, frozen)
		}
		if grown := list[from+sim.TickRate].delay; grown < 5 {
			t.Errorf("seed %d: the delay is %.2f after a second of jitter", seed, grown)
		}
		back := to
		for back < frames && list[back].delay > leastDelay {
			back++
		}
		t.Logf("seed %d: the delay is back %.1f s after the jitter", seed, float64(back-to)/sim.TickRate)
		if back-to > 7*sim.TickRate {
			t.Errorf("seed %d: the delay is still %.2f", seed, list[to+7*sim.TickRate].delay)
		}
	}
}

func TestStallsAndDelay(t *testing.T) {
	const from, length, frames = 10 * sim.TickRate, sim.TickRate / 2, 40 * sim.TickRate
	stall := func(first, period, length int) func() delayRun {
		return func() delayRun {
			return delayRun{arrive: func(now int) int {
				if since := now - first; since >= 0 && (period == 0 && since < length || period > 0 && since%period < length) {
					if period > 0 {
						since %= period
					}
					return length - since
				}
				return 0
			}}
		}
	}
	list := compareDelays(t, "one stall of 0.5 s", stall(from, 0, length), frames, from, from+10*sim.TickRate)
	for i, f := range list {
		if f.delay > 4 {
			t.Fatalf("frame %d: one stall has made a delay of %.2f", i, f.delay)
		}
	}
	list = compareDelays(t, "stalls of 9 ticks every second", stall(from, sim.TickRate, 9), frames, from+3*sim.TickRate, frames)
	if frozen, _, _ := summary(list[from+3*sim.TickRate:]); frozen > 1 {
		t.Errorf("%.2f%% of frames are frozen by repeated stalls", frozen)
	}
}

func TestPauseIsNoJitter(t *testing.T) {
	const from, frames = 10 * sim.TickRate, 30 * sim.TickRate
	for _, length := range []int{1, 7, 30, 5 * sim.TickRate} {
		list := delayRun{arrive: steady, sent: func(now int) bool { return now < from || now >= from+length }}.play(t, frames)
		for i, f := range list {
			if f.delay != leastDelay {
				t.Fatalf("a pause of %d ticks, frame %d: the delay is %.2f", length, i, f.delay)
			}
			if resumed := from + length + steady(0) + 2*snapshotInterval; i > resumed && f.frozen {
				t.Fatalf("a pause of %d ticks, frame %d: the picture is frozen after it", length, i)
			}
		}
	}
}

func TestDelayWhileTheClientSleeps(t *testing.T) {
	d := displayDelay{ticks: leastDelay}
	tick := uint64(0)
	for frame := range 20 * sim.TickRate {
		if frame == 10*sim.TickRate {
			for range 300 {
				tick += snapshotInterval
				d.arrived(tick, float64(frame)/sim.TickRate)
			}
		} else if frame%snapshotInterval == 0 {
			tick += snapshotInterval
			d.arrived(tick, float64(frame)/sim.TickRate)
		}
		if got := d.next(); got > leastDelay+1 {
			t.Fatalf("frame %d: the delay is %.2f after a sleep", frame, got)
		}
	}
}

func TestDelayIsBounded(t *testing.T) {
	const last = 1 << 40
	for name, step := range map[string]func(i int) uint64{
		"every tick":  func(int) uint64 { return 1 },
		"huge steps":  func(int) uint64 { return last / 4000 },
		"mixed steps": func(i int) uint64 { return 1 + uint64(i%7)*uint64(i%40) },
		"to the end": func(i int) uint64 {
			if i == 100 {
				return last - 1000
			}
			return 1
		},
	} {
		for _, perFrame := range []int{1, 2, 100} {
			d := displayDelay{ticks: leastDelay}
			tick := uint64(0)
			for i := range 1000 {
				tick += step(i)
				d.arrived(tick, float64(i/perFrame)/sim.TickRate)
				if got := d.next(); !(got >= leastDelay && got <= mostDelay) {
					t.Fatalf("%s, %d in a frame: the delay is %v", name, perFrame, got)
				}
				if len(d.arrivals) > 4*sim.TickRate+1 {
					t.Fatalf("%s: %d arrivals are remembered", name, len(d.arrivals))
				}
			}
			if tick > last {
				t.Fatalf("%s: tick %d is not possible", name, tick)
			}
		}
	}
}
