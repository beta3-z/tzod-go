package sim

import "testing"

func gaussDuel(t *testing.T, angle float32) (w *World, turret, tank *Body) {
	t.Helper()
	w = emptyWorld(t)
	at := Vec2{600, 600}
	turret = newTurret(KindTurretGauss, at, 0)
	turret.ID, turret.Health, turret.HealthMax = w.newID(), 50, 50
	w.add(turret)
	w.lookout.add(turret)
	tank = putTank(w, "default", at.Add(Direction(angle).Mul(300)), Vec2{1, 0})
	return w, turret, tank
}

func TestGaussTurretStaysOutWhileItSeesATank(t *testing.T) {
	for _, angle := range []float32{0, 1.5, 3} {
		w, turret, tank := gaussDuel(t, angle)
		var shots []float64
		opened := false
		for range 12 * TickRate {
			tank.Health, tank.HealthMax = 1e6, 1e6
			w.Step()
			for _, e := range w.TakeEvents() {
				if e.Type == EventShoot {
					shots = append(shots, w.time)
				}
			}
			_, open, _ := turret.Turret()
			if opened = opened || open == 1; opened && open < 1 {
				t.Fatalf("angle %v: the turret hides at %.2f s", angle, w.time)
			}
		}
		if len(shots) < 21 || len(shots) > 25 {
			t.Errorf("angle %v: %d shots", angle, len(shots))
		}
		for i := 1; i < len(shots); i++ {
			want := 0.2
			if i%2 == 0 {
				want = gaussTurretRest
			}
			if pause := shots[i] - shots[i-1]; abs(float32(pause-want)) > 2*Step {
				t.Errorf("angle %v: shot %d comes after %.3f s, want %.3f", angle, i, pause, want)
			}
		}
	}
}

func TestGaussTurretHidesAtOnceWithoutATank(t *testing.T) {
	w, turret, tank := gaussDuel(t, 0)
	for range 2 * TickRate {
		tank.Health, tank.HealthMax = 1e6, 1e6
		w.Step()
	}
	if _, open, _ := turret.Turret(); open != 1 {
		t.Fatalf("the turret is open by %v", open)
	}
	for y := float32(400); y < 800; y += BlockSize {
		put(w, KindConcrete, Vec2{752, y})
	}
	run(w, TickRate)
	if _, open, _ := turret.Turret(); open != 0 {
		t.Errorf("a second without a tank in sight, the turret is open by %v", open)
	}
}
