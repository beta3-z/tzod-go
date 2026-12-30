package sim

import (
	"maps"
	"slices"
	"testing"
)

type crateHits struct {
	compared, moved int
	off             float64
	worst           float32
	still           float64
}

func shootCrate(t *testing.T, class string, boosted bool, health float32) crateHits {
	t.Helper()
	s, own := emptyScene(t, false)
	equip := func(class string) {
		item, err := s.w.Create(class, own.Pos)
		if err != nil {
			t.Fatal(err)
		}
		if err := s.w.Equip(own, item.(*Pickup)); err != nil {
			t.Fatal(err)
		}
	}
	equip(class)
	if boosted {
		equip("pu_booster")
	}
	crate := put(s.w, KindCrate, Vec2{1000, 1006})
	crate.Health, crate.HealthMax = health, health
	start := crate.Pos
	s.drive = func(tick int) {
		own.tank.control = Control{RotateWeapon: true, Attack: tick > 20 && tick < 120}
	}
	const ticks = 240
	sent := map[uint32]BodyState{}
	var waiting []Removed
	history := make([]moment, ticks+1)
	for _, b := range s.w.Movable() {
		sent[b.ID] = b.State()
		s.p.Set(b.State())
	}
	var h crateHits
	for tick := 1; tick <= ticks; tick++ {
		history[tick] = s.moveServer(tick, sent, &waiting)
		at := tick - othersLag
		if at < 1 || at%othersEvery != 0 {
			continue
		}
		from := history[at]
		for _, r := range from.removed {
			s.p.Remove(r.ID)
		}
		for _, b := range from.bodies {
			s.p.Set(b)
		}
		s.p.Own(from.tank.ID)
		s.p.Sync(uint64(at), from.shots, from.control, from.reload)
		for i := at + 1; i <= tick; i++ {
			s.p.Step(history[i].control)
		}
		got, known := s.p.Body(crate.ID)
		if !known {
			continue
		}
		if crate.dead {
			if got.Pos != start {
				t.Fatalf("%s: a broken crate is moved to %v", class, got.Pos)
			}
			continue
		}
		off := got.Pos.Sub(crate.Pos).Len()
		h.compared++
		h.off += float64(off)
		h.worst = max(h.worst, off)
		h.still += float64(sent[crate.ID].Pos.Sub(crate.Pos).Len())
		if s.p.Pushed()[crate.ID] == uint64(tick) {
			h.moved++
		}
	}
	if !crate.dead && crate.Pos == start {
		t.Fatalf("%s: the crate is not moved", class)
	}
	return h
}

func TestShotsPushCratesInPrediction(t *testing.T) {
	for _, class := range []string{"weap_cannon", "weap_autocannon", "weap_minigun", "weap_gauss", "weap_rockets", "weap_ripper"} {
		for _, boosted := range []bool{false, true} {
			h := shootCrate(t, class, boosted, 1e6)
			mean := h.off / float64(h.compared)
			t.Logf("%-16s boosted %-5v off by %.3f, worst %.1f, %d of %d ticks moved by the player", class, boosted, mean, h.worst, h.moved, h.compared)
			if h.moved < 5 || mean > 0.5 {
				t.Errorf("%s, boosted %v: off by %.3f, moved in %d ticks", class, boosted, mean, h.moved)
			}
		}
	}
}

func TestShotThatBreaksACrateDoesNotMoveIt(t *testing.T) {
	for _, class := range []string{"weap_cannon", "weap_gauss", "weap_plazma"} {
		shootCrate(t, class, false, 30)
	}
}

func TestFuseOfAForgottenShotIsDropped(t *testing.T) {
	s, own := emptyScene(t, false)
	s.p.Set(own.State())
	s.p.Own(own.ID)
	s.p.player.projSerial = 5
	light := func() { s.p.w.fuses = map[uint32]fuse{3: {at: 1}, 4: {at: 9}, 5: {at: 9}, 6: {at: 9}} }
	light()
	s.p.Sync(2*TickRate, []ShotState{{Serial: 5, Kind: KindRocket, Pos: Vec2{500, 500}, Velocity: Vec2{1, 0}}}, Control{}, 0)
	if got := slices.Sorted(maps.Keys(s.p.w.fuses)); !slices.Equal(got, []uint32{4}) {
		t.Errorf("fuses %v are left, want only that of the shot that has hit", got)
	}
}

func TestTurningTankPushesCrateInPrediction(t *testing.T) {
	s, own := emptyScene(t, false)
	crate := put(s.w, KindCrate, own.Pos.Add(Vec2{3, 37}))
	start := crate.Pos
	for _, b := range s.w.Movable() {
		s.p.Set(b.State())
	}
	s.p.Own(own.ID)
	s.p.Sync(0, nil, Control{}, 0)
	pushedWithoutDriving := 0
	for range 60 {
		s.p.Step(Control{Steering: Vec2{0, 1}})
		if at, ok := s.p.Pushed()[crate.ID]; ok && at == s.p.w.tick {
			pushedWithoutDriving++
		}
	}
	got, _ := s.p.Body(crate.ID)
	t.Logf("the crate is moved by %.2f, pushed in %d ticks", got.Pos.Sub(start).Len(), pushedWithoutDriving)
	if got.Pos == start || pushedWithoutDriving == 0 {
		t.Error("a turning tank does not push the crate")
	}
}

func TestSpinningBodyPushes(t *testing.T) {
	s, own := emptyScene(t, false)
	crate := put(s.w, KindCrate, own.Pos.Add(Vec2{40, 0}))
	for _, b := range s.w.Movable() {
		s.p.Set(b.State())
	}
	s.p.Own(own.ID)
	tank, box := s.p.own, s.p.w.bodies[crate.ID]
	touch := func() map[uint32]uint64 {
		s.p.w.tick++
		s.p.w.contacts = []contact{{a: tank, b: box}}
		s.p.notePushed()
		s.p.w.contacts = nil
		return s.p.pushed
	}
	if got := touch(); len(got) != 0 {
		t.Errorf("a resting tank pushes %v", got)
	}
	tank.dyn.av = 1
	if got := touch()[crate.ID]; got != s.p.w.tick {
		t.Errorf("a spinning tank pushed the crate in tick %d, want %d", got, s.p.w.tick)
	}
	tank.dyn.av, box.dyn.av = 0, 1
	s.p.w.tick++
	s.p.notePushed()
	if got := s.p.pushed[crate.ID]; got != s.p.w.tick {
		t.Errorf("a crate that still spins was noted in tick %d, want %d", got, s.p.w.tick)
	}
}

func TestFusesBurnInOrderOfTime(t *testing.T) {
	push := func(fuses map[uint32]fuse) Vec2 {
		s, _ := emptyScene(t, false)
		crate := put(s.w, KindCrate, Vec2{1000, 1000})
		crate.Health, crate.HealthMax = 30, 30
		s.p.Set(crate.State())
		w := s.p.w
		w.tick, w.time = 10, 10*tickSeconds
		w.fuses = fuses
		w.burnFuses()
		return w.bodies[crate.ID].dyn.impulse
	}
	first, second := 9.2*tickSeconds, 9.8*tickSeconds
	weak := fuse{at: first, kind: KindExplosionStandard, pos: Vec2{970, 1000}, amount: 30}
	strong := fuse{at: second, kind: KindExplosionStandard, pos: Vec2{1000, 970}, amount: 90}
	want := push(map[uint32]fuse{1: weak, 2: strong})
	if want.X == 0 || want.Y != 0 {
		t.Fatalf("the first blast pushes, the second breaks the crate: %v", want)
	}
	if got := push(map[uint32]fuse{2: weak, 1: strong}); got != want {
		t.Errorf("the push is %v, in order of time it is %v", got, want)
	}
}
