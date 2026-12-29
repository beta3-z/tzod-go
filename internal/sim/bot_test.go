package sim

import "testing"

// TestBotsOfAllLevelsShoot plays with a tank that stands still and counts
// the shots and the kills of the bots.
func TestBotsOfAllLevelsShoot(t *testing.T) {
	for level, name := range []string{"easy", "medium", "hard"} {
		t.Run(name, func(t *testing.T) {
			shots, deaths := 0, 0
			for seed := range uint32(5) {
				w := loadWorld(t, "ex3dm4")
				w.seed = seed + 1
				human := w.AddPlayer("human", "", "", 0)
				for range 3 {
					w.AddBot("bot", "", "", 0, Difficulty(level))
				}
				for range 120 * TickRate {
					w.Step()
					for _, e := range w.TakeEvents() {
						switch {
						case e.Type == EventShoot:
							shots++
						case e.Type == EventKill && e.ID == human.ID && e.Ref != 0 && e.Ref != human.ID:
							deaths++
						}
					}
				}
			}
			t.Logf("%d shots, %d kills of the human in 10 minutes", shots, deaths)
			if shots == 0 || deaths == 0 {
				t.Error("the bots do not fight")
			}
		})
	}
}
