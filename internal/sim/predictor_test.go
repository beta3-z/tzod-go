package sim

import (
	"math/rand/v2"
	"os"
	"testing"

	"tzod/internal/mapfile"
)

// TestPredictorFollowsServer drives a tank in the real world and repeats its
// movement in the predictor with a delay, as the client does.
func TestPredictorFollowsServer(t *testing.T) {
	data, err := os.ReadFile("../../data/maps/dm2.tzod")
	if err != nil {
		t.Fatal(err)
	}
	m, err := mapfile.Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	w, err := NewWorld(m, 3)
	if err != nil {
		t.Fatal(err)
	}
	p, err := NewPredictor(m)
	if err != nil {
		t.Fatal(err)
	}
	const delay = 8 // ticks
	pl := w.AddPlayer("", "heavy", "", 0)
	p.SetClass(pl.ID, "heavy")
	rnd := rand.New(rand.NewPCG(1, 1))
	var controls []Control
	var states []BodyState
	var c Control
	compared, worst := 0, float32(0)
	for tick := range 40 * TickRate {
		if tick%25 == 0 {
			c = Control{Steering: Direction(rnd.Float32() * twoPi), Gas: rnd.Float32()*2 - 0.5, RotateWeapon: true, WeaponAngle: rnd.Float32() * 6, Pickup: true, Attack: tick%50 == 0}
		}
		w.SetControl(pl, c)
		w.Step()
		for _, r := range w.TakeRemoved() {
			p.Remove(r.ID)
		}
		if pl.tank == nil {
			controls, states = nil, nil
			continue
		}
		controls, states = append(controls, c), append(states, pl.tank.State())
		if n := len(states); n > delay && states[n-1-delay].Weapon == states[n-1].Weapon {
			p.Set(states[n-1-delay])
			if !p.Own(pl.tank.ID) {
				t.Fatal("the tank is lost")
			}
			for _, c := range controls[n-delay:] {
				p.Step(c)
			}
			got, _ := p.State()
			compared++
			worst = max(worst, got.Pos.Sub(pl.tank.Pos).Len())
		}
	}
	if compared < 500 {
		t.Fatalf("only %d comparisons", compared)
	}
	// Crates and explosions are unknown to the predictor, the rest is the same.
	if worst > 25 {
		t.Errorf("prediction is off by %v pixels", worst)
	}
	t.Logf("%d comparisons, worst difference %.3f", compared, worst)
}
