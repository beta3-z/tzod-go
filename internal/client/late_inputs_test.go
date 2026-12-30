package client

import (
	"math/rand/v2"
	"testing"

	"tzod/internal/server"
)

var lateClasses = []string{"weap_minigun", "weap_autocannon", "weap_plazma", "weap_cannon"}

func throughServer(class string, up func() int) tickSession {
	return tickSession{
		classes: []string{class}, attack: shootInBursts, queue: &server.InputQueue{},
		down: constant(4), up: up,
	}
}

func stall(from, length int) func() int {
	tick := -1
	return func() int {
		tick++
		if tick >= from && tick < from+length {
			return 4 + from + length - tick
		}
		return 4
	}
}

func losing(seed uint64, percent int) func() bool {
	rnd := rand.New(rand.NewPCG(seed, 7))
	return func() bool { return rnd.IntN(100) < percent }
}

func TestShotsAreSeenOnceWhileTheQueueDrains(t *testing.T) {
	for _, class := range lateClasses {
		for from := 140; from < 180; from += 4 {
			c := throughServer(class, stall(from, 13))
			waiting, tick := 0, 0
			c.watch = func(g *game) {
				tick++
				if tick > 600 {
					waiting = max(waiting, len(g.pending))
				}
			}
			fired, seen := c.play(t, 1000)
			if seen != fired || fired < 5 {
				t.Errorf("%s, stall at %d: %d shots are seen, the server has fired %d", class, from, seen, fired)
			}
			if waiting > 11 {
				t.Errorf("%s, stall at %d: %d inputs wait for an answer", class, from, waiting)
			}
		}
	}
}

func TestLateInputs(t *testing.T) {
	const seeds = 20
	for _, class := range lateClasses {
		for _, c := range []struct {
			name             string
			late, lost, most int
		}{
			{"2 ticks", 2, 0, 0},
			{"12 ticks", 12, 0, 3},
			{"20 ticks", 20, 0, 6},
			{"30 ticks", 30, 0, 14},
			{"1% lost", 0, 1, 1},
			{"5% lost", 0, 5, 1},
			{"20% lost", 0, 20, 3},
		} {
			total, extra := 0, 0
			for seed := range uint64(seeds) {
				session := throughServer(class, jitter(seed, 0, c.late))
				session.lost = losing(seed, c.lost)
				fired, seen := session.play(t, 1000)
				if seen < fired || fired < 5 {
					t.Errorf("%s, %s, seed %d: %d shots are seen, the server has fired %d", class, c.name, seed, seen, fired)
				}
				total, extra = total+fired, extra+seen-fired
			}
			if extra*100 > total*c.most {
				t.Errorf("%s, %s: %d extra shots for %d, want at most %d%%", class, c.name, extra, total, c.most)
			}
		}
	}
}

func TestShortPressFiresOneShot(t *testing.T) {
	const from = 220
	for _, class := range lateClasses {
		for _, x := range []struct{ length, most int }{{0, 1}, {10, 1}, {13, 2}, {30, 2}} {
			for at := from; at < from+40; at += 3 {
				c := throughServer(class, stall(from, x.length))
				c.attack = func(tick int) bool { return tick == at }
				fired, seen := c.play(t, 400)
				if fired != 1 || seen < 1 || seen > x.most {
					t.Errorf("%s, stall of %d ticks, press at %d: %d shots are seen, the server has fired %d", class, x.length, at, seen, fired)
				}
			}
		}
	}
}
