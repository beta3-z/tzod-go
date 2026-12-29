package sim

import (
	"math"
	"sync"
	"sync/atomic"
	"testing"
)

// TestBotLevels plays with a tank that drives in circles and counts how often
// the bots destroy it. Single games differ a lot, so there are many of them.
func TestBotLevels(t *testing.T) {
	const games, seconds = 60, 120
	var kills [3]int64
	for level := range Hard + 1 {
		var total atomic.Int64
		var wg sync.WaitGroup
		for seed := range uint32(games) {
			w := loadWorld(t, "ex3dm4")
			w.seed = seed*77 + 1
			wg.Go(func() { total.Add(int64(killsInGame(w, level, seconds*TickRate))) })
		}
		wg.Wait()
		kills[level] = total.Load()
		if kills[level] == 0 {
			t.Errorf("bots of level %d do not fight", level)
		}
	}
	t.Logf("kills in %d minutes by level: %v", games*seconds/60, kills)
	if 3*kills[Easy] > 2*min(kills[Medium], kills[Hard]) {
		t.Errorf("easy bots are too strong: %v kills by level", kills)
	}
}

func killsInGame(w *World, level Difficulty, ticks int) (kills int) {
	human := w.AddPlayer("human", "", "", 0)
	for range 3 {
		w.AddBot("bot", "", "", 0, level)
	}
	for tick := range ticks {
		if human.tank != nil {
			angle := math.Mod(float64(tick)/100, 2*math.Pi)
			human.tank.tank.control = Control{Steering: Direction(float32(angle)), Gas: 1}
		}
		w.Step()
		for _, e := range w.TakeEvents() {
			if e.Type == EventKill && e.ID == human.ID && e.Ref != 0 && e.Ref != human.ID {
				kills++
			}
		}
	}
	return kills
}
