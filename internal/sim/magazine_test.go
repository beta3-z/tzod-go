package sim

import "testing"

func fireAndReload(t *testing.T, class string, boosted bool, control func(tick int) Control, ticks int) (states []BodyState, shots, reloads []int) {
	t.Helper()
	w, _, pl := armed(t, class, boosted, false)
	for tick := range ticks {
		w.SetControl(pl, control(tick))
		w.Step()
		tank := pl.Tank()
		tank.Health, tank.HealthMax = 1e6, 1e6
		states = append(states, w.State(tank))
		for _, e := range w.TakeEvents() {
			switch e.Type {
			case EventShoot:
				shots = append(shots, tick)
			case EventReload:
				reloads = append(reloads, tick)
			}
		}
	}
	return states, shots, reloads
}

func TestMagazineFillsFromEmpty(t *testing.T) {
	const pressed, length, second = 60, 222, 600
	for name, control := range map[string]func(tick int) Control{
		"early": func(tick int) Control {
			return Control{Attack: tick < pressed || tick > second, Reload: tick == pressed}
		},
		"key is held": func(tick int) Control {
			return Control{Attack: tick < pressed || tick > second, Reload: tick >= pressed && tick < second}
		},
		"while it shoots":  func(tick int) Control { return Control{Attack: true, Reload: tick == pressed} },
		"after every shot": func(tick int) Control { return Control{Attack: true} },
	} {
		t.Run(name, func(t *testing.T) {
			states, shots, reloads := fireAndReload(t, "weap_autocannon", false, control, 900)
			start := reloads[0]
			if name != "after every shot" && (start != pressed || len(shots) < 5) {
				t.Fatalf("reloads at %v after shots at %v", reloads, shots[:5])
			}
			if left := states[start].Charge; left > 0.01 {
				t.Errorf("the reload starts with %.2f", left)
			}
			for tick := start + 1; tick < start+length-1; tick++ {
				step := states[tick].Charge - states[tick-1].Charge
				if step < 0.004 || step > 0.005 {
					t.Fatalf("tick %d: the magazine changes by %.4f", tick-start, step)
				}
			}
			next := 0
			for _, tick := range shots {
				if tick > start && next == 0 {
					next = tick
				}
			}
			if next < start+length-1 || states[start+length+1].Charge < 0.95 {
				t.Errorf("a shot %d ticks after the reload, the magazine has %.2f", next-start, states[start+length+1].Charge)
			}
			fired := 0
			for _, tick := range shots {
				if tick > start && (len(reloads) < 2 || tick <= reloads[1]) {
					fired++
				}
			}
			if len(reloads) > 1 && fired != 30 {
				t.Errorf("%d shots after the reload", fired)
			}
		})
	}
}

func TestNothingToReload(t *testing.T) {
	for _, c := range []struct {
		class   string
		boosted bool
	}{{"weap_autocannon", true}, {"weap_rockets", false}, {"weap_bfg", false}, {"weap_cannon", false}, {"weap_ram", false}, {"weap_minigun", false}} {
		run := func(reload bool) []int {
			_, shots, _ := fireAndReload(t, c.class, c.boosted, func(tick int) Control {
				return Control{Attack: tick/40%4 != 3, Reload: reload && tick%7 == 0}
			}, 400)
			return shots
		}
		with, without := run(true), run(false)
		if len(with) != len(without) {
			t.Errorf("%s: %d shots with the key, %d without", c.class, len(with), len(without))
		}
	}
	_, _, reloads := fireAndReload(t, "weap_autocannon", false, func(int) Control { return Control{Reload: true} }, 60)
	if len(reloads) != 0 {
		t.Error("a full magazine is reloaded")
	}
}

func TestEarlyReloadIsPredicted(t *testing.T) {
	const lag, ticks = 9, 900
	w, p, pl := armed(t, "weap_autocannon", false, false)
	control := func(tick int) Control { return Control{Attack: tick/40%4 != 3, Reload: tick%300 == 100} }
	type snapshot struct {
		tank  BodyState
		shots []ShotState
	}
	history := make([]snapshot, ticks+1)
	real := 0
	for tick := 1; tick <= ticks; tick++ {
		w.SetControl(pl, control(tick))
		w.Step()
		tank := pl.Tank()
		tank.Health, tank.HealthMax = 1e6, 1e6
		history[tick] = snapshot{w.State(tank), ownShotStates(w, pl)}
		for _, e := range w.TakeEvents() {
			if e.Type == EventReload && tick > lag {
				real++
			}
		}
	}
	reported := 0
	for now := 1; now+lag <= ticks; now++ {
		from, to := history[now], history[now+lag].tank
		p.Set(from.tank)
		p.Own(from.tank.ID)
		p.Sync(uint64(now), from.shots, control(now), from.tank.Reload)
		for i := 1; i <= lag; i++ {
			p.Step(control(now + i))
			for _, e := range p.TakeEvents() {
				if e.Type == EventReload {
					reported++
				}
			}
		}
		got, _ := p.State()
		if got.ShotSerial != to.ShotSerial || abs(got.Charge-to.Charge) > 0.001 {
			t.Fatalf("tick %d: shot %d with %.3f left, the server has %d with %.3f", now+lag, got.ShotSerial, got.Charge, to.ShotSerial, to.Charge)
		}
	}
	if real < 3 || reported != real {
		t.Errorf("%d reloads are predicted, the server has %d", reported, real)
	}
}
