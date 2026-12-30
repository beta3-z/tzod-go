package sim

import (
	"math"
	"sync"
	"sync/atomic"
	"testing"
)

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
			if e.Type == EventKill && e.ID == human.ID && e.Player != 0 && e.Player != human.ID {
				kills++
			}
		}
	}
	return kills
}

func TestSpread(t *testing.T) {
	for _, kind := range []Kind{KindRockets, KindAutoCannon, KindCannon, KindPlasma, KindGauss, KindRipper, KindMinigun} {
		w := emptyWorldSize(t, 200)
		b := putTank(w, "", Vec2{3200, 3200}, Vec2{1, 0})
		if err := w.Equip(b, w.addPickup(w.newPickup(w.newID(), kind, b.Pos))); err != nil {
			t.Fatal(err)
		}
		var worst, promised float32
		for range 60 * TickRate {
			b.tank.control = Control{Attack: true, RotateWeapon: true}
			before := b.tank.weapon.Dir
			w.Step()
			for _, e := range w.TakeEvents() {
				if e.Type == EventLaunch {
					cos := max(e.Dir.Norm().Dot(before), e.Dir.Norm().Dot(b.tank.weapon.Dir))
					worst = max(worst, float32(math.Acos(float64(min(cos, 1)))))
				}
			}
			_, stray := b.State().Spread(1)
			promised = max(promised, stray)
		}
		t.Logf("kind %d: promised %.4f, got %.4f", kind, promised, worst)
		if worst > promised+0.005 || worst < promised*0.8 {
			t.Errorf("kind %d: promised %.4f, got %.4f", kind, promised, worst)
		}
	}
}

func TestBotsDoNotGetStuck(t *testing.T) {
	const games, ticks, near, longest, most = 8, 120 * TickRate, 30, 4 * TickRate, 8
	var driven, stuck atomic.Int64
	var wg sync.WaitGroup
	for _, name := range []string{"dm1", "ex3dm4"} {
		for seed := range uint32(games) {
			w := loadWorld(t, name)
			w.seed = seed*7919 + 1
			for i := range 4 {
				w.AddBot("bot", "", "", 0, Medium+Difficulty(i%2))
			}
			wg.Go(func() {
				type stay struct {
					tank            *Body
					at              Vec2
					ticks, unwanted int
				}
				stays := map[*Player]*stay{}
				for range ticks {
					w.Step()
					for _, p := range w.players {
						s := stays[p]
						if p.tank == nil {
							continue
						}
						driven.Add(1)
						if s == nil || s.tank != p.tank || p.tank.Pos.Sub(s.at).Len() > near {
							stays[p] = &stay{tank: p.tank, at: p.tank.Pos}
							continue
						}
						s.ticks++
						if !p.bot.hasFarToGo(w, p.tank) {
							s.unwanted++
						}
						if s.ticks == longest && s.unwanted*4 < longest {
							stuck.Add(1)
						}
					}
				}
			})
		}
	}
	wg.Wait()
	t.Logf("bots got stuck %d times in %d minutes", stuck.Load(), driven.Load()/TickRate/60)
	if driven.Load() == 0 || stuck.Load() > most {
		t.Errorf("bots got stuck %d times", stuck.Load())
	}
}

func (a *bot) hasFarToGo(w *World, b *Body) bool {
	if len(a.path) == 0 || a.path[len(a.path)-1].Sub(b.Pos).Len() < 2*BlockSize {
		return false
	}
	return a.target == nil || !a.canHit(w, b, a.target)
}
