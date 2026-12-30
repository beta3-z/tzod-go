package client

import (
	"math"
	"testing"
	"time"

	"tzod/internal/server"
	"tzod/internal/sim"
)

var badNetwork = Network{Lag: 150 * time.Millisecond, Jitter: 40 * time.Millisecond, LossPercent: 2}

func badRoad(every int, seed uint64) func() int {
	const tick = time.Second / sim.TickRate
	r := newRoad(badNetwork, time.Duration(every)*tick, seed)
	now := time.Unix(1000, 0)
	return func() int {
		now = now.Add(time.Duration(every) * tick)
		return int(math.Ceil(float64(r.arrival(now).Sub(now)) / float64(tick)))
	}
}

func TestGoodRoadAddsOnlyTheLag(t *testing.T) {
	now := time.Unix(1000, 0)
	for lag, want := range map[time.Duration]time.Duration{0: 0, 150 * time.Millisecond: 75 * time.Millisecond} {
		r := newRoad(Network{Lag: lag}, inputsApart, 1)
		for range 1000 {
			now = now.Add(inputsApart)
			if got := r.arrival(now).Sub(now); got != want {
				t.Fatalf("a lag of %v delays a message by %v", lag, got)
			}
		}
	}
}

func TestLossComesAloneAndInBursts(t *testing.T) {
	const messages = 1_000_000
	for _, percent := range []float64{1, 5, 20, mostLoss} {
		r := newRoad(Network{LossPercent: percent}, inputsApart, 1)
		lost, pairs, before := 0, 0, false
		for range messages {
			now := r.lost()
			if now {
				lost++
				if before {
					pairs++
				}
			}
			before = now
		}
		got := 100 * float64(lost) / messages
		again := 100 * float64(pairs) / float64(lost)
		t.Logf("%v%%: lost %.2f%%, after another lost one %.1f%%", percent, got, again)
		if math.Abs(got-percent) > percent*0.05 {
			t.Errorf("%.2f%% are lost, want %v%%", got, percent)
		}
		if percent < mostLoss && again < got+5 {
			t.Errorf("only %.1f%% are lost after another one, there are no bursts", again)
		}
	}
}

func TestLostMessageHoldsTheNextOnes(t *testing.T) {
	r := newRoad(badNetwork, inputsApart, 3)
	now, last := time.Unix(1000, 0), time.Time{}
	held, longest := 0, time.Duration(0)
	for range 100_000 {
		now = now.Add(inputsApart)
		at := r.arrival(now)
		if at.Before(last) {
			t.Fatal("messages change their order")
		}
		if at.Equal(last) {
			held++
		}
		delay := at.Sub(now)
		if delay < badNetwork.Lag/2 {
			t.Fatalf("a message comes in %v", delay)
		}
		last, longest = at, max(longest, delay)
	}
	t.Logf("%d messages wait for others, the longest delay is %v", held, longest)
	if held < 1000 || longest < 250*time.Millisecond || longest > 4*time.Second {
		t.Errorf("%d messages wait for others, the longest delay is %v", held, longest)
	}
}

func TestNoShotIsMissedOverABadNetwork(t *testing.T) {
	for _, class := range []string{"weap_minigun", "weap_cannon"} {
		for seed := range uint64(5) {
			c := tickSession{classes: []string{class}, attack: shootInBursts, down: badRoad(snapshotInterval, seed), up: badRoad(1, seed+50), queue: &server.InputQueue{}}
			fired, seen := c.play(t, 1000)
			t.Logf("%s, seed %d: %d shots are seen, the server has fired %d", class, seed, seen, fired)
			if fired < 5 || seen < fired {
				t.Errorf("%s, seed %d: %d shots are seen, the server has fired %d", class, seed, seen, fired)
			}
		}
	}
}

func TestImpossibleNetworks(t *testing.T) {
	for _, n := range []Network{{Lag: -1}, {Jitter: -1}, {LossPercent: -1}, {LossPercent: 51}, {LossPercent: math.NaN()}} {
		if n.check() == nil {
			t.Errorf("%+v is accepted", n)
		}
	}
	if err := badNetwork.check(); err != nil {
		t.Error(err)
	}
}
