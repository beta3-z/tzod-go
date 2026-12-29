package sim

import (
	"math"
	"os"
	"testing"
	"time"

	"tzod/internal/mapfile"
)

// useMap does with a received map what a client does.
func useMap(t *testing.T, data []byte) {
	if _, err := mapfile.Pack(data); err != nil {
		return // the client refuses it as well
	}
	m, err := mapfile.Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	w, err := NewWorld(m, 0)
	if err != nil {
		return
	}
	w.Bodies(func(b *Body) { b.State() })
	p, err := NewPredictor(m)
	if err != nil {
		t.Fatal(err)
	}
	p.Set(BodyState{ID: 1 << 30, Kind: KindTank, PlayerID: 1, Pos: Vec2{X: 100, Y: 100}, Dir: Vec2{X: 1}, Health: 1, HealthMax: 1})
	p.Own(1 << 30)
	for range 10 {
		p.Step(Control{Gas: 1, Steering: Vec2{X: 1}})
	}
}

func FuzzReceivedMap(f *testing.F) {
	for _, name := range []string{"dm1", "01"} {
		data, err := os.ReadFile("../../data/maps/" + name + ".tzod")
		if err != nil {
			f.Fatal(err)
		}
		f.Add(data)
	}
	f.Fuzz(func(t *testing.T, data []byte) { useMap(t, data) })
}

// TestWorstMapIsFast loads the heaviest maps that may come from the network.
func TestWorstMapIsFast(t *testing.T) {
	for _, class := range []string{"wall_brick", "crate", "turret_cannon", "pu_health", "weap_gauss", "trigger", "respawn_point"} {
		m := &mapfile.Map{Attrs: map[string]mapfile.Value{"width": mapfile.Int(512), "height": mapfile.Int(512)}}
		for i := range 150_000 {
			at := i / 64 // 28 blocks in a row
			m.Objects = append(m.Objects, mapfile.NewObject(class).
				With("x", mapfile.Float(float32(at%28*32+16))).With("y", mapfile.Float(float32(at/28*32+16))))
		}
		data, err := m.Encode()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := mapfile.Pack(data); err != nil {
			t.Fatalf("%s: %v", class, err)
		}
		start := time.Now()
		useMap(t, data)
		t.Logf("%s: %v", class, time.Since(start))
		if time.Since(start) > 20*time.Second { // with the race detector too
			t.Errorf("%s: %v", class, time.Since(start))
		}
	}
}

// TestHostileStates gives the predictor what an honest server never sends.
func TestHostileStates(t *testing.T) {
	data, err := os.ReadFile("../../data/maps/dm1.tzod")
	if err != nil {
		t.Fatal(err)
	}
	m, err := mapfile.Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	nan, inf := float32(math.NaN()), float32(math.Inf(1))
	for _, x := range []float32{nan, inf, -inf, 1e30, -1e30, 0} {
		for kind := range Kind(255) {
			p, err := NewPredictor(m)
			if err != nil {
				t.Fatal(err)
			}
			if kind > 60 && kind%50 != 0 {
				continue
			}
			for _, id := range []uint32{0, 1, 1 << 30} {
				s := BodyState{ID: id, Kind: kind, PlayerID: 1, Pos: Vec2{x, x}, Dir: Vec2{x, x}, Velocity: Vec2{x, x}, Rotation: x, Health: x, HealthMax: x, Corner: 255, Weapon: kind, Aim: x, AimSpeed: x, Charge: x, Flags: 255}
				p.Set(s)
				p.Set(s)
				p.Own(id)
				p.Step(Control{Gas: 1, Steering: Vec2{X: 1}, RotateWeapon: true, Attack: true})
				p.State()
				p.Remove(id)
			}
		}
	}
}
