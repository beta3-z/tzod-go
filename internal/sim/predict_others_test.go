package sim

import (
	"math/rand/v2"
	"testing"

	"tzod/internal/mapfile"
)

const (
	othersLag   = 9
	othersEvery = 2
)

type prediction struct {
	compared              int
	off, turned           float64
	worstOff, worstTurned float32
	jerked                float64
	shots, extra, missing int
}

func (e *prediction) add(o prediction) {
	e.compared += o.compared
	e.off += o.off
	e.turned += o.turned
	e.jerked += o.jerked
	e.worstOff = max(e.worstOff, o.worstOff)
	e.worstTurned = max(e.worstTurned, o.worstTurned)
	e.shots += o.shots
	e.extra += o.extra
	e.missing += o.missing
}

func (e *prediction) mean() float64 { return e.off / float64(e.compared) }

func (e *prediction) meanTurn() float64 { return e.turned / float64(e.compared) }

func (e *prediction) log(t *testing.T, name string) {
	t.Helper()
	t.Logf("%-14s %5d compared, off by %.3f, worst %.1f, turned by %.4f, worst %.3f, corrected by %.3f, %d shots, %d extra, %d missing",
		name, e.compared, e.mean(), e.worstOff, e.meanTurn(), e.worstTurned, e.jerked/float64(e.compared), e.shots, e.extra, e.missing)
}

type scene struct {
	w     *World
	p     *Predictor
	own   *Player
	drive func(tick int)
	ticks int
	near  float32
	still bool
}

type moment struct {
	bodies  []BodyState
	removed []Removed
	tank    *Body
	state   BodyState
	control Control
	reload  float64
	shots   []ShotState
}

func (s *scene) step(c Control) {
	movable := s.p.w.movable
	if s.still {
		s.p.w.movable = nil
	}
	s.p.Step(c)
	s.p.w.movable = movable
}

func (s *scene) moveServer(tick int, sent map[uint32]BodyState, waiting *[]Removed) moment {
	s.drive(tick)
	s.w.Step()
	s.w.TakeEvents()
	*waiting = append(*waiting, s.w.TakeRemoved()...)
	var m moment
	if tank := s.own.Tank(); tank != nil {
		m = moment{tank: tank, state: tank.State(), control: tank.tank.control, reload: s.w.ReloadTime(tank), shots: ownShotStates(s.w, s.own)}
	}
	if tick%othersEvery == 0 {
		m.removed, *waiting = *waiting, nil
		for _, b := range s.w.Movable() {
			if state := b.State(); b.tank != nil || sent[b.ID] != state {
				sent[b.ID] = state
				m.bodies = append(m.bodies, state)
			}
		}
	}
	return m
}

func (s *scene) crowded(tank *Body) bool {
	for _, b := range s.w.Movable() {
		if b != tank && b.Pos.Sub(tank.Pos).Len() < s.near {
			return true
		}
	}
	return false
}

func angleBetween(a, b Vec2) float32 {
	d := abs(a.Angle() - b.Angle())
	return min(d, twoPi-d)
}

func (s *scene) run() prediction {
	sent := map[uint32]BodyState{}
	history := make([]moment, s.ticks+1)
	var waiting []Removed
	var e prediction
	for _, b := range s.w.Movable() {
		sent[b.ID] = b.State()
		s.p.Set(b.State())
	}
	for tick := 1; tick <= s.ticks; tick++ {
		history[tick] = s.moveServer(tick, sent, &waiting)
		now, at := history[tick], tick-othersLag
		if at < 1 || at%othersEvery != 0 {
			continue
		}
		from := history[at]
		s.step(history[tick-1].control)
		s.step(now.control)
		shown, _ := s.p.State()
		for _, r := range from.removed {
			s.p.Remove(r.ID)
		}
		for _, b := range from.bodies {
			s.p.Set(b)
		}
		if from.tank == nil {
			s.p.Own(0)
			continue
		}
		s.p.Own(from.tank.ID)
		s.p.Sync(uint64(at), from.shots, from.control, from.reload)
		for i := at + 1; i <= tick; i++ {
			s.step(history[i].control)
		}
		if from.tank != now.tank || from.state.Weapon != now.state.Weapon || s.near > 0 && !s.crowded(now.tank) {
			continue
		}
		got, _ := s.p.State()
		off, turned := got.Pos.Sub(now.state.Pos).Len(), angleBetween(got.Dir, now.state.Dir)
		one := prediction{compared: 1, off: float64(off), turned: float64(turned), worstOff: off, worstTurned: turned}
		if shown.ID == got.ID {
			one.jerked = float64(shown.Pos.Sub(got.Pos).Len())
		}
		one.compareShots(s.p.Shots(), now.shots)
		e.add(one)
	}
	return e
}

func (e *prediction) compareShots(predicted, real []ShotState) {
	left := map[uint32]bool{}
	for _, s := range real {
		left[s.Serial] = true
	}
	for _, s := range predicted {
		e.shots++
		if !left[s.Serial] {
			e.extra++
		}
		delete(left, s.Serial)
	}
	e.missing += len(left)
}

func emptyScene(t testing.TB, still bool) (scene, *Body) {
	t.Helper()
	m := &mapfile.Map{Attrs: map[string]mapfile.Value{"width": mapfile.Int(64), "height": mapfile.Int(64)}}
	w, err := NewWorld(m, 1)
	if err != nil {
		t.Fatal(err)
	}
	p, err := NewPredictor(m)
	if err != nil {
		t.Fatal(err)
	}
	s := scene{w: w, p: p, ticks: 200, still: still}
	own := s.put(DefaultTankClass, Vec2{800, 1000}, Vec2{1, 0})
	s.own = own.tank.player
	return s, own
}

func (s *scene) put(class string, pos, dir Vec2) *Body {
	b := putTank(s.w, class, pos, dir)
	b.tank.player.tank = b
	b.Health, b.HealthMax = 1e6, 1e6
	s.p.SetClass(b.tank.player.ID, class)
	return b
}

func ramming(t *testing.T, still, headOn, turning bool) prediction {
	t.Helper()
	var e prediction
	for i := range 60 {
		rnd := rand.New(rand.NewPCG(7, uint64(i)))
		s, own := emptyScene(t, still)
		way := Direction(twoPi/4 + rnd.Float32() - 0.5)
		if headOn {
			way = Direction(twoPi/2 + (rnd.Float32()-0.5)*0.3)
		}
		meet := Vec2{1000 + rnd.Float32()*100, 1000}
		other := s.put([]string{DefaultTankClass, "heavy"}[i%2], meet.Sub(way.Mul(180+rnd.Float32()*80)), way)
		c := Control{Gas: 1, Steering: way}
		s.drive = func(tick int) {
			if turning && tick%25 == 0 {
				c = Control{Gas: float32(rnd.IntN(3)) / 2, Steering: Direction(way.Angle() + rnd.Float32()*2 - 1)}
			}
			other.tank.control = c
			own.tank.control = Control{Gas: 1, Steering: Vec2{1, 0}}
		}
		e.add(s.run())
	}
	return e
}

func pushingCrates(t *testing.T, still bool) prediction {
	t.Helper()
	var e prediction
	for i := range 30 {
		rnd := rand.New(rand.NewPCG(8, uint64(i)))
		s, own := emptyScene(t, still)
		for range 4 {
			crate := put(s.w, KindCrate, Vec2{950 + rnd.Float32()*300, 975 + rnd.Float32()*50})
			crate.Health, crate.HealthMax = 1e6, 1e6
		}
		s.drive = func(tick int) {
			own.tank.control = Control{Gas: 1, Steering: Direction(Direction(float32(tick)/40).Y * 0.3)}
		}
		e.add(s.run())
	}
	return e
}

func shootingAtMoving(t *testing.T, still bool, class string) prediction {
	t.Helper()
	var e prediction
	for i := range 12 {
		rnd := rand.New(rand.NewPCG(10, uint64(i)))
		s, own := emptyScene(t, still)
		s.ticks = 600
		gun, err := s.w.Create(class, own.Pos)
		if err != nil {
			t.Fatal(err)
		}
		if err := s.w.Equip(own, gun.(*Pickup)); err != nil {
			t.Fatal(err)
		}
		other := s.put(DefaultTankClass, Vec2{1050 + rnd.Float32()*300, 900}, Vec2{0, 1})
		s.drive = func(tick int) {
			way := Vec2{0, 1}
			if tick/60%2 == 1 {
				way.Y = -1
			}
			other.tank.control = Control{Gas: 1, Steering: way}
			own.tank.control = Control{Attack: true, RotateWeapon: true}
		}
		e.add(s.run())
	}
	return e
}

func battle(t *testing.T, still, chase bool, near float32) prediction {
	t.Helper()
	var e prediction
	for i := range 40 {
		m := loadPredictorMap(t)
		w, err := NewWorld(m, uint32(i+1))
		if err != nil {
			t.Fatal(err)
		}
		p, err := NewPredictor(m)
		if err != nil {
			t.Fatal(err)
		}
		var all []*Player
		for range 8 {
			all = append(all, w.AddBot("", DefaultTankClass, "", 0, Hard))
		}
		own := all[0]
		if chase {
			own.bot = nil
		}
		s := scene{w: w, p: p, own: own, ticks: 10 * TickRate, near: near, still: still}
		var c Control
		s.drive = func(tick int) {
			for _, b := range w.tanks {
				b.Health = b.HealthMax
			}
			if chase && own.Tank() != nil {
				if tick%10 == 0 {
					c = Control{Gas: 1, Steering: wayToNearest(w, own.Tank())}
				}
				w.SetControl(own, c)
			}
		}
		e.add(s.run())
	}
	return e
}

func wayToNearest(w *World, from *Body) Vec2 {
	var way Vec2
	for _, b := range w.tanks {
		if d := b.Pos.Sub(from.Pos); b != from && (way == Vec2{} || d.Len() < way.Len()) {
			way = d
		}
	}
	return way.Norm()
}

func TestOthersMoveInPrediction(t *testing.T) {
	const contact = 60
	for _, c := range []struct {
		name string
		most float64
		run  func(t *testing.T, still bool) prediction
	}{
		{"crossing", 0.4, func(t *testing.T, still bool) prediction { return ramming(t, still, false, false) }},
		{"crossing, turning", 0.7, func(t *testing.T, still bool) prediction { return ramming(t, still, false, true) }},
		{"head-on", 0.75, func(t *testing.T, still bool) prediction { return ramming(t, still, true, false) }},
		{"head-on, turning", 0.8, func(t *testing.T, still bool) prediction { return ramming(t, still, true, true) }},
		{"crates", 0.05, pushingCrates},
		{"bots", 0.8, func(t *testing.T, still bool) prediction { return battle(t, still, false, 0) }},
		{"bots in contact", 0.65, func(t *testing.T, still bool) prediction { return battle(t, still, false, contact) }},
		{"chase", 0.6, func(t *testing.T, still bool) prediction { return battle(t, still, true, 0) }},
		{"chase in contact", 0.6, func(t *testing.T, still bool) prediction { return battle(t, still, true, contact) }},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			before, after := c.run(t, true), c.run(t, false)
			before.log(t, "standing still")
			after.log(t, "moving")
			if after.compared < 500 || before.compared != after.compared {
				t.Fatalf("%d and %d comparisons", before.compared, after.compared)
			}
			if after.mean() > before.mean()*c.most {
				t.Errorf("off by %.3f, it was %.3f with others standing still", after.mean(), before.mean())
			}
			if after.worstOff > before.worstOff {
				t.Errorf("the worst is %.1f, it was %.1f with others standing still", after.worstOff, before.worstOff)
			}
		})
	}
}

func TestOwnShotsMeetMovingTanks(t *testing.T) {
	for _, class := range []string{"weap_cannon", "weap_plazma", "weap_rockets", "weap_autocannon", "weap_minigun"} {
		t.Run(class, func(t *testing.T) {
			t.Parallel()
			before, after := shootingAtMoving(t, true, class), shootingAtMoving(t, false, class)
			before.log(t, "standing still")
			after.log(t, "moving")
			if wrong, was := after.extra+after.missing, before.extra+before.missing; wrong*2 > was {
				t.Errorf("%d shots end in a wrong tick, it was %d with others standing still", wrong, was)
			}
		})
	}
}

func TestPushedCrateReturnsToServerState(t *testing.T) {
	s, own := emptyScene(t, false)
	crate := put(s.w, KindCrate, own.Pos.Add(Vec2{45, 5}))
	s.p.Set(own.State())
	s.p.Set(crate.State())
	s.p.Own(own.ID)
	want := s.p.w.bodies[crate.ID].State()
	for snapshot := range 5 {
		s.p.Set(own.State())
		s.p.Own(own.ID)
		s.p.Sync(uint64(snapshot*othersEvery), nil, Control{}, 0)
		if got := s.p.w.bodies[crate.ID].State(); got != want {
			t.Fatalf("snapshot %d: the crate is at %+v, the server has it at %+v", snapshot, got, want)
		}
		for range 60 {
			s.p.Step(Control{Gas: 1, Steering: Vec2{1, 0}})
		}
		if moved := s.p.w.bodies[crate.ID].Pos.Sub(want.Pos).Len(); moved < 20 {
			t.Fatalf("the crate is pushed only by %.1f", moved)
		}
	}
	s.p.Remove(crate.ID)
	s.p.Sync(100, nil, Control{}, 0)
	if len(s.p.sent) != 1 {
		t.Errorf("%d states are kept", len(s.p.sent))
	}
}

func TestPredictedCrateHasMassOfMap(t *testing.T) {
	crate := mapfile.NewObject("crate").With("x", mapfile.Float(300)).With("y", mapfile.Float(300)).
		With("inv_m", mapfile.Float(0.7)).With("inv_i", mapfile.Float(0.02)).With("Nx", mapfile.Float(123))
	m := &mapfile.Map{
		Attrs:   map[string]mapfile.Value{"width": mapfile.Int(20), "height": mapfile.Int(20)},
		Objects: []mapfile.Object{crate},
	}
	w, err := NewWorld(m, 1)
	if err != nil {
		t.Fatal(err)
	}
	p, err := NewPredictor(m)
	if err != nil {
		t.Fatal(err)
	}
	real := w.Movable()[0]
	p.Set(real.State())
	if got := *p.w.bodies[real.ID].dyn; got != *real.dyn {
		t.Errorf("the crate has %+v, the server has %+v", got, *real.dyn)
	}
}

func BenchmarkReplay(b *testing.B) {
	for _, c := range []struct {
		name  string
		steps int
		still bool
		gap   float32
	}{
		{"9 inputs, still", 9, true, 150}, {"9 inputs, moving", 9, false, 150},
		{"120 inputs, still", 120, true, 150}, {"120 inputs, moving", 120, false, 150},
		{"120 inputs, pressed, still", 120, true, 38}, {"120 inputs, pressed, moving", 120, false, 38},
	} {
		b.Run(c.name, func(b *testing.B) {
			s, own := emptyScene(b, c.still)
			var states []BodyState
			for i := range 15 {
				at := own.Pos.Add(Vec2{float32(i%4+1) * c.gap, float32(i/4) * c.gap})
				other := s.put(DefaultTankClass, at, Vec2{-1, 0})
				other.dyn.lv = Vec2{-150, 0}
				states = append(states, other.State())
			}
			states = append(states, own.State())
			for b.Loop() {
				for _, state := range states {
					s.p.Set(state)
				}
				s.p.Own(own.ID)
				s.p.Sync(1, nil, Control{}, 0)
				for range c.steps {
					s.step(Control{Gas: 1, Steering: Vec2{1, 0}})
				}
			}
		})
	}
}
