package sim

import (
	"math"
	"os"
	"testing"

	"tzod/internal/mapfile"
)

func loadPredictorMap(t *testing.T) *mapfile.Map {
	t.Helper()
	data, err := os.ReadFile("../../data/maps/dm2.tzod")
	if err != nil {
		t.Fatal(err)
	}
	m, err := mapfile.Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func ownShotStates(w *World, pl *Player) []ShotState {
	var shots []ShotState
	for _, p := range w.Projectiles() {
		if p.OwnerID() != pl.ID {
			continue
		}
		shots = append(shots, ShotState{
			ID: p.ID, Serial: p.serial, Kind: p.Kind, Boosted: p.Boosted, Pos: p.Pos, Start: p.Pos,
			Velocity: p.Dir.Mul(p.Speed), KindState: p.KindState(),
		})
	}
	return shots
}

func TestPredictorFollowsShots(t *testing.T) {
	classes := []string{
		"weap_rockets", "weap_autocannon", "weap_cannon", "weap_plazma", "weap_gauss",
		"weap_bfg", "weap_ripper", "weap_minigun", "weap_zippo",
	}
	for _, class := range classes {
		for _, boosted := range []bool{false, true} {
			name := class
			if boosted {
				name += "+"
			}
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				m := loadPredictorMap(t)
				w, err := NewWorld(m, 5)
				if err != nil {
					t.Fatal(err)
				}
				pred, err := NewPredictor(m)
				if err != nil {
					t.Fatal(err)
				}
				pl := w.AddPlayer("tester", DefaultTankClass, "", 0)
				w.respawn(pl)
				tank := pl.Tank()
				weapon, err := w.Create(class, tank.Pos)
				if err != nil {
					t.Fatal(err)
				}
				if err := w.Equip(tank, weapon.(*Pickup)); err != nil {
					t.Fatal(err)
				}
				if boosted {
					booster, err := w.Create("pu_booster", tank.Pos)
					if err != nil {
						t.Fatal(err)
					}
					if err := w.Equip(tank, booster.(*Pickup)); err != nil {
						t.Fatal(err)
					}
				}
				tank.Health, tank.HealthMax = 1e6, 1e6
				pred.SetClass(pl.ID, DefaultTankClass)
				pred.Set(tank.State())
				if !pred.Own(tank.ID) {
					t.Fatal("the tank is lost")
				}
				actorsAtStart := len(pred.w.actors)

				const delay, total = 9, 300
				controls := make([]Control, total+1)
				states := make([]BodyState, total+1)
				reloads := make([]float64, total+1)
				shotsAt := make([][]ShotState, total+1)
				shotTicks := map[uint32]int{}
				states[0] = w.State(tank)
				reloads[0] = w.ReloadTime(tank)
				shotsAt[0] = ownShotStates(w, pl)

				for tick := 1; tick <= total; tick++ {
					c := Control{Attack: true, RotateWeapon: true, WeaponAngle: 0.3}
					controls[tick] = c
					w.SetControl(pl, c)
					w.Step()
					if pl.Tank() == nil {
						t.Fatalf("the tank died at tick %d", tick)
					}
					if tank := pl.Tank(); tank != nil {
						states[tick] = w.State(tank)
						reloads[tick] = w.ReloadTime(tank)
					}
					shotsAt[tick] = ownShotStates(w, pl)
					shotTicks[tank.tank.shotSerial] = tick
				}

				seenEvents := map[uint32]bool{}
				events, repeated := 0, 0
				var serverTotal, predTotal, ticksWithServer, emptyPred, countMismatch, matched int
				for tick := delay; tick <= total; tick++ {
					T := tick - delay
					pred.Set(states[T])
					if !pred.Own(tank.ID) {
						t.Fatal("the tank is lost")
					}
					pred.Sync(uint64(T), shotsAt[T], controls[T], reloads[T])
					if class == "weap_minigun" {
						got := pred.own.tank.weapon.weapon.heat
						want := states[T].Charge * MinigunCooling
						if math.Abs(float64(got-want)) > 1e-4 {
							t.Fatalf("tick %d: heat %.4f, server %.4f", T, got, want)
						}
					}
					if n := len(pred.w.actors); n != actorsAtStart {
						t.Fatalf("%d actors instead of %d: the prediction leaks them", n, actorsAtStart)
					}
					for k := T + 1; k <= tick; k++ {
						pred.Step(controls[k])
						for _, e := range pred.TakeEvents() {
							if e.Type != EventShoot {
								continue
							}
							events++
							if seenEvents[e.Shot] {
								repeated++
							}
							seenEvents[e.Shot] = true
						}
					}
					server, own := shotsAt[tick], pred.Shots()
					serverTotal += len(server)
					predTotal += len(own)
					if len(server) > 0 {
						ticksWithServer++
						if len(own) == 0 {
							emptyPred++
						}
					}
					known := map[uint32]ShotState{}
					for _, s := range server {
						known[s.Serial] = s
					}
					for _, s := range own {
						if s.Serial == 0 {
							t.Fatalf("tick %d: a projectile without a number", tick)
						}
						if real, ok := known[s.Serial]; ok {
							matched++
							if real.Kind != s.Kind {
								t.Fatalf("tick %d: projectile %#x is of kind %d, on the server %d", tick, s.Serial, s.Kind, real.Kind)
							}
							if s.Serial&shardBit == 0 && s.Kind != KindFireSpark && real.Pos.Sub(s.Pos).Len() > 100 {
								t.Errorf("tick %d: projectile %d is %.0f pixels away", tick, s.Serial, real.Pos.Sub(s.Pos).Len())
							}
						}
						if s.Serial != 0 && s.ID != localShot|s.Serial {
							t.Fatalf("tick %d: projectile %d has unstable ID %#x", tick, s.Serial, s.ID)
						}
					}
					if len(own) != len(server) {
						countMismatch++
					}
				}
				if repeated != 0 {
					t.Errorf("%d firing events were reported more than once", repeated)
				}
				shots := tank.tank.shotSerial
				if events != int(shots) {
					t.Errorf("%d firing events for %d server shots", events, shots)
					for serial := uint32(1); serial <= shots; serial++ {
						if !seenEvents[serial] {
							t.Logf("missing firing serial %d, server fired at tick %d", serial, shotTicks[serial])
						}
					}
				}
				if emptyPred > 0 {
					t.Errorf("%d ticks had server projectiles but no predicted ones", emptyPred)
				}
				if matched*10 < serverTotal*8 {
					t.Errorf("only %d of %d projectile-ticks have the same number as on the server", matched, serverTotal)
				}
				if serverTotal > 0 && predTotal*10 < serverTotal*8 {
					t.Errorf("prediction has %d projectile-ticks, server %d", predTotal, serverTotal)
				}
				t.Logf("%s: %d shots, %d events; projectile-ticks server %d, predicted %d, ticks with server %d, empty %d, count mismatches %d",
					name, shots, events, serverTotal, predTotal, ticksWithServer, emptyPred, countMismatch)
			})
		}
	}
}

func TestPredictorShotIDs(t *testing.T) {
	m := loadPredictorMap(t)
	w, err := NewWorld(m, 5)
	if err != nil {
		t.Fatal(err)
	}
	pred, err := NewPredictor(m)
	if err != nil {
		t.Fatal(err)
	}
	pl := w.AddPlayer("tester", DefaultTankClass, "", 0)
	w.respawn(pl)
	tank := pl.Tank()
	rockets, err := w.Create("weap_rockets", tank.Pos)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.Equip(tank, rockets.(*Pickup)); err != nil {
		t.Fatal(err)
	}
	pred.SetClass(pl.ID, DefaultTankClass)
	pred.Set(tank.State())
	pred.Own(tank.ID)
	pred.Sync(w.Tick(), nil, Control{Attack: false}, 0)

	c := Control{Attack: true}
	for range 20 {
		w.SetControl(pl, c)
		w.Step()
		pred.Step(c)
	}
	before := pred.Shots()
	if len(before) == 0 {
		t.Fatal("no rockets were predicted")
	}
	muzzle := 0
	for _, s := range before {
		if s.Kind != KindRocket {
			continue
		}
		d := s.Start.Sub(pred.own.Pos).Len()
		if d < 10 || d > 25 {
			t.Errorf("a rocket starts %.1f pixels from the tank, not at its muzzle", d)
		}
		muzzle++
	}
	if muzzle == 0 {
		t.Fatal("no rockets are in flight")
	}
	pred.Sync(w.Tick(), ownShotStates(w, pl), c, w.ReloadTime(pl.Tank()))
	for range 6 {
		pred.Step(c)
	}
	after := pred.Shots()
	bySerial := map[uint32]ShotState{}
	for _, s := range after {
		bySerial[s.Serial] = s
	}
	found := 0
	for _, s := range before {
		if s.Serial == 0 {
			continue
		}
		if now, ok := bySerial[s.Serial]; ok {
			found++
			if now.ID != s.ID {
				t.Errorf("projectile %d changed its ID from %#x to %#x", s.Serial, s.ID, now.ID)
			}
		}
	}
	if found == 0 {
		t.Fatal("the server did not confirm a predicted rocket")
	}
}

func predictTank(t *testing.T, weapon Kind) (*Predictor, BodyState) {
	t.Helper()
	p, err := NewPredictor(loadPredictorMap(t))
	if err != nil {
		t.Fatal(err)
	}
	s := BodyState{ID: 1 << 20, Kind: KindTank, PlayerID: 1, Pos: Vec2{200, 200}, Dir: Vec2{1, 0}, Health: 1, HealthMax: 1, Weapon: weapon}
	p.Set(s)
	if !p.Own(s.ID) {
		t.Fatal("no tank")
	}
	return p, s
}

func TestHostileTimes(t *testing.T) {
	for _, tick := range []uint64{1 << 53, 1<<60 + 120, math.MaxUint64 - 10} {
		p, _ := predictTank(t, KindZippo)
		p.Sync(tick, nil, Control{Attack: true}, 0.01)
		for range 300 {
			p.Step(Control{Attack: true})
		}
	}
}

func TestShotsEndWhereTheyHit(t *testing.T) {
	for _, class := range []string{"weap_cannon", "weap_plazma", "weap_autocannon"} {
		m := loadPredictorMap(t)
		w, err := NewWorld(m, 5)
		if err != nil {
			t.Fatal(err)
		}
		pl := w.AddPlayer("tester", DefaultTankClass, "", 0)
		w.respawn(pl)
		gun, err := w.Create(class, pl.Tank().Pos)
		if err != nil {
			t.Fatal(err)
		}
		if err := w.Equip(pl.Tank(), gun.(*Pickup)); err != nil {
			t.Fatal(err)
		}
		pred, err := NewPredictor(m)
		if err != nil {
			t.Fatal(err)
		}
		pred.SetClass(pl.ID, DefaultTankClass)
		hits, ends := map[uint32]Vec2{}, map[uint32]Vec2{}
		serials := map[uint32]uint32{}
		for range 200 {
			tank := pl.Tank()
			pred.Set(tank.State())
			pred.Own(tank.ID)
			pred.Sync(w.Tick(), ownShotStates(w, pl), Control{Attack: true}, w.ReloadTime(tank))
			pred.Step(Control{Attack: true})
			for _, s := range pred.TakeEnded() {
				ends[s.Serial] = s.Pos
			}
			w.SetControl(pl, Control{Attack: true})
			launched := pl.projSerial
			w.Step()
			for _, e := range w.TakeEvents() {
				switch {
				case e.Type == EventLaunch && e.Player == pl.ID:
					launched++
					serials[e.ID] = launched
				case e.Type == EventHit && e.Value == 0:
					hits[serials[e.ID]] = e.Pos
				}
			}
		}
		compared := 0
		for serial, hit := range hits {
			end, ok := ends[serial]
			if !ok {
				continue
			}
			compared++
			if d := end.Sub(hit).Len(); d > 5 {
				t.Errorf("%s: shot %d ends %.0f pixels from the hit", class, serial, d)
			}
		}
		if compared == 0 || compared < len(hits)-1 {
			t.Errorf("%s: %d ends for %d hits", class, compared, len(hits))
		}
	}
}

func armed(t *testing.T, class string, boosted, byScript bool) (*World, *Predictor, *Player) {
	t.Helper()
	m := loadPredictorMap(t)
	m.Objects = append(m.Objects, mapfile.NewObject(class).With("x", mapfile.Float(200)).With("y", mapfile.Float(200)))
	id := uint32(len(m.Objects))
	w, err := NewWorld(m, 5)
	if err != nil {
		t.Fatal(err)
	}
	p, err := NewPredictor(m)
	if err != nil {
		t.Fatal(err)
	}
	pl := w.AddPlayer("tester", DefaultTankClass, "", 0)
	p.SetClass(pl.ID, DefaultTankClass)
	w.respawn(pl)
	gun := w.Pickups()[id]
	if byScript {
		late, err := w.Create(class, pl.Tank().Pos)
		if err != nil {
			t.Fatal(err)
		}
		gun = late.(*Pickup)
	}
	if err := w.Equip(pl.Tank(), gun); err != nil {
		t.Fatal(err)
	}
	if boosted {
		booster, err := w.Create("pu_booster", pl.Tank().Pos)
		if err != nil {
			t.Fatal(err)
		}
		if err := w.Equip(pl.Tank(), booster.(*Pickup)); err != nil {
			t.Fatal(err)
		}
	}
	return w, p, pl
}

func TestPredictedShotsFlyLikeReal(t *testing.T) {
	for _, class := range []string{
		"weap_rockets", "weap_autocannon", "weap_cannon", "weap_plazma", "weap_gauss", "weap_bfg", "weap_ripper", "weap_minigun",
	} {
		for _, boosted := range []bool{false, true} {
			for _, byScript := range []bool{false, true} {
				name := class
				if boosted {
					name += ", boosted"
				}
				if byScript {
					name += ", by script"
				}
				t.Run(name, func(t *testing.T) { compareShots(t, class, boosted, byScript) })
			}
		}
	}
}

func compareShots(t *testing.T, class string, boosted, byScript bool) {
	const lag, ticks = 9, 900
	w, p, pl := armed(t, class, boosted, byScript)
	control := func(tick int) Control {
		return Control{
			Steering: Direction(float32(tick/90) * 1.7), Gas: 0.6, RotateWeapon: true, WeaponAngle: float32(tick / 60),
			Attack: tick/40%4 != 3,
		}
	}
	type snapshot struct {
		tank  BodyState
		shots []ShotState
	}
	history := make([]snapshot, ticks+1)
	for tick := 1; tick <= ticks; tick++ {
		w.SetControl(pl, control(tick))
		w.Step()
		tank := pl.Tank()
		tank.Health, tank.HealthMax = 1e6, 1e6
		history[tick] = snapshot{w.State(tank), ownShotStates(w, pl)}
	}
	compared, far, missing, extra := 0, 0, 0, 0
	var worst, turned, moved float32
	for now := 30; now+lag <= ticks; now += 2 {
		from, to := history[now], history[now+lag]
		p.Set(from.tank)
		p.Own(from.tank.ID)
		p.Sync(uint64(now), from.shots, control(now), from.tank.Reload)
		for i := 1; i <= lag; i++ {
			p.Step(control(now + i))
		}
		state, _ := p.State()
		turned = max(turned, abs(state.Dir.Cross(to.tank.Dir)))
		moved = max(moved, state.Pos.Sub(to.tank.Pos).Len())
		if state.ShotSerial != to.tank.ShotSerial {
			t.Errorf("tick %d: shot %d is predicted, the server is at %d", now+lag, state.ShotSerial, to.tank.ShotSerial)
		}
		real := map[uint32]ShotState{}
		for _, s := range to.shots {
			if s.Serial > from.tank.ProjSerial {
				real[s.Serial] = s
			}
		}
		for _, s := range p.Shots() {
			if s.Serial <= from.tank.ProjSerial {
				continue
			}
			r, ok := real[s.Serial]
			if !ok {
				extra++
				continue
			}
			delete(real, s.Serial)
			compared++
			shift := r.Pos.Sub(s.Pos).Len()
			worst = max(worst, shift)
			if shift > 1 {
				far++
			}
		}
		missing += len(real)
	}
	t.Logf("%d compared, %d far, %d missing, %d extra, worst shift %.2f pixels, the tank is moved by %.2f, turned by %.4f", compared, far, missing, extra, worst, moved, turned)
	if compared == 0 {
		t.Error("nothing to compare")
	}
	if ownDisksPushTheTank := class == "weap_ripper"; ownDisksPushTheTank {
		if (far+missing+extra)*10 > compared {
			t.Error("too many shots are predicted wrong")
		}
		return
	}
	mostMoved := float32(1)
	if ownBlastPushesTheTank := class == "weap_cannon" && boosted; ownBlastPushesTheTank {
		mostMoved = 4
	}
	mostFar, mostLost := 0, 0
	if firstShotAfterSnapshotMissesTheTurn := byScript; firstShotAfterSnapshotMissesTheTurn {
		mostFar, mostLost = compared/8, compared/100
	}
	if far > mostFar || missing+extra > mostLost || moved > mostMoved || turned > 0.001 {
		t.Error("the prediction differs from the server")
	}
}

func TestFlamesStayInSpread(t *testing.T) {
	const near, far = 290, 312
	flames, outside := 0, 0
	for seed := range uint32(40) {
		w := loadWorld(t, "dm2")
		w.seed = seed*7919 + 1
		for _, b := range w.bodies {
			if b.dyn == nil {
				w.remove(b, false, nil)
			}
		}
		w.dropGone()
		pl := w.AddPlayer("tester", DefaultTankClass, "", 0)
		w.respawn(pl)
		tank := pl.Tank()
		w.moveTo(tank, Vec2{500, 400})
		tank.Dir = Vec2{1, 0}
		gun, err := w.Create("weap_zippo", tank.Pos)
		if err != nil {
			t.Fatal(err)
		}
		if err := w.Equip(tank, gun.(*Pickup)); err != nil {
			t.Fatal(err)
		}
		_, stray := tank.State().Spread((near + far) / 2)
		seen := map[uint32]bool{}
		for range 300 {
			w.SetControl(pl, Control{Attack: true})
			w.Step()
			for _, p := range w.projectiles {
				way := p.Pos.Sub(tank.Pos)
				if d := way.Len(); d < near || d > far || seen[p.ID] {
					continue
				}
				seen[p.ID] = true
				flames++
				if abs(way.Y) > stray {
					outside++
				}
			}
		}
	}
	t.Logf("%d of %d flames are outside", outside, flames)
	if flames < 5000 || outside*25 > flames {
		t.Errorf("%d of %d flames are outside", outside, flames)
	}
}

func TestSpreadHasNoPattern(t *testing.T) {
	const shots = 20000
	w := loadWorld(t, "dm1")
	for _, tank := range []uint32{1, 2, 500, 501} {
		var list []float64
		for serial := range uint32(shots) {
			w.seeded(tank, serial, func() { list = append(list, float64(w.randomFloat(2))-1) })
		}
		for _, step := range []int{1, 2, 3, 30} {
			var product float64
			for i := range len(list) - step {
				product += list[i] * list[i+step]
			}
			if c := 3 * product / float64(len(list)-step); math.Abs(c) > 0.03 {
				t.Errorf("tank %d: shots %d apart are alike, correlation %.3f", tank, step, c)
			}
		}
		const parts = 20
		var count [parts]int
		for _, x := range list {
			count[min(parts-1, int((x+1)/2*parts))]++
		}
		for i, n := range count {
			if n < shots/parts*85/100 || n > shots/parts*115/100 {
				t.Errorf("tank %d: %d shots in part %d, want about %d", tank, n, i, shots/parts)
			}
		}
	}
}

func TestShotsOutliveTheTank(t *testing.T) {
	p, s := predictTank(t, KindRockets)
	p.Sync(1, nil, Control{Attack: true}, 0)
	p.Step(Control{Attack: true})
	shots := p.Shots()
	if len(shots) != 1 {
		t.Fatalf("%d shots", len(shots))
	}
	p.Remove(s.ID)
	p.Sync(2, shots, Control{Attack: false}, 0)
	p.Step(Control{Attack: true})
	after := p.Shots()
	if len(after) != 1 || after[0].ID != shots[0].ID || after[0].Pos == shots[0].Pos {
		t.Errorf("before the death %v, after it %v", shots, after)
	}

	w, err := NewWorld(loadPredictorMap(t), 5)
	if err != nil {
		t.Fatal(err)
	}
	pl := w.AddPlayer("tester", DefaultTankClass, "", 0)
	w.respawn(pl)
	first := w.launch(KindRocket, pl.Tank().Pos, Vec2{X: 1}, pl.Tank(), pl, false)
	w.remove(pl.Tank(), true, nil)
	w.respawn(pl)
	if second := w.launch(KindRocket, pl.Tank().Pos, Vec2{X: 1}, pl.Tank(), pl, false); first.Serial() == second.Serial() {
		t.Error("two projectiles of a player have the same number")
	}
}

func TestRocketFollowsOnlyItsTarget(t *testing.T) {
	p, own := predictTank(t, KindRockets)
	enemy := BodyState{ID: 1<<20 + 1, Kind: KindTank, PlayerID: 2, Pos: own.Pos.Add(Vec2{100, 15}), Dir: Vec2{1, 0}, Velocity: Vec2{0, 50}, Health: 1, HealthMax: 1}
	p.Set(enemy)
	rocket := ShotState{ID: 5, Serial: 1, Kind: KindRocket, Boosted: true, Pos: own.Pos, Velocity: Vec2{speedRocket, 0}}
	for _, target := range []uint32{0, enemy.PlayerID} {
		rocket.KindState = float32(target)
		p.Sync(1, []ShotState{rocket}, Control{Attack: false}, 0)
		p.Step(Control{})
		if turned := p.Shots()[0].Velocity.Y != 0; turned != (target != 0) {
			t.Errorf("target %d, turned %v", target, turned)
		}
		if aux := p.Shots()[0].KindState; aux != rocket.KindState {
			t.Errorf("target %v instead of %v", aux, rocket.KindState)
		}
	}
}

func TestShardsOfOneDiskHaveUniqueSerials(t *testing.T) {
	w, err := NewWorld(loadPredictorMap(t), 5)
	if err != nil {
		t.Fatal(err)
	}
	pl := w.AddPlayer("tester", DefaultTankClass, "", 0)
	w.respawn(pl)
	const mostBounces = 15
	disk := w.launch(KindDisk, Vec2{200, 200}, Vec2{X: speedDisk}, pl.Tank(), pl, true)
	disk.bounces = mostBounces
	w.TakeEvents()
	for range mostBounces + 1 {
		w.turnDisk(disk, Vec2{200, 200}, Vec2{X: -1})
	}
	if disk.turns != mostBounces {
		t.Errorf("%d turns", disk.turns)
	}
	seen := map[uint32]bool{disk.Serial(): true}
	shards := w.TakeEvents()
	for _, e := range shards {
		if seen[e.Serial] {
			t.Errorf("serial %#x is used twice", e.Serial)
		}
		seen[e.Serial] = true
	}
	if want := 11*mostBounces + 14; len(shards) != want {
		t.Errorf("%d shards, want %d", len(shards), want)
	}
}

func TestHeatAfterPause(t *testing.T) {
	for _, class := range []string{"weap_minigun", "weap_zippo"} {
		for _, pause := range []int{0, 20, 60, 200} {
			m := loadPredictorMap(t)
			w, err := NewWorld(m, 5)
			if err != nil {
				t.Fatal(err)
			}
			pl := w.AddPlayer("tester", DefaultTankClass, "", 0)
			w.respawn(pl)
			tank := pl.Tank()
			gun, err := w.Create(class, tank.Pos)
			if err != nil {
				t.Fatal(err)
			}
			if err := w.Equip(tank, gun.(*Pickup)); err != nil {
				t.Fatal(err)
			}
			run := func(ticks int, attack bool) {
				for range ticks {
					w.SetControl(pl, Control{Attack: attack})
					w.Step()
				}
			}
			run(120, true)
			run(pause, false)
			p, err := NewPredictor(m)
			if err != nil {
				t.Fatal(err)
			}
			state := w.State(tank)
			p.Set(state)
			p.Own(tank.ID)
			p.Sync(w.Tick(), nil, Control{Attack: pause == 0}, state.Reload)
			for tick := range 9 {
				run(1, true)
				p.Step(Control{Attack: true})
				got, want := p.own.tank.weapon.weapon.heat, tank.tank.weapon.weapon.heat
				if abs(got-want) > 1e-3 {
					t.Errorf("%s after a pause of %d, tick %d: heat %.3f, server %.3f", class, pause, tick, got, want)
				}
			}
		}
	}
}

func TestPredictedDisksBounceLikeReal(t *testing.T) {
	for _, boosted := range []bool{false, true} {
		p, s := predictTank(t, KindRipper)
		least := 6
		if boosted {
			s.Flags |= FlagBooster
			least = 12
		}
		seen := map[int]bool{}
		for serial := range uint32(200) {
			s.ShotSerial = serial
			p.Set(s)
			p.Sync(1, nil, Control{Attack: true}, 0)
			p.Step(Control{Attack: true})
			disk := p.w.projectiles[0]
			seen[disk.bounces+disk.turns] = true
		}
		for n := range seen {
			if n < least || n > least+3 {
				t.Errorf("boosted %v: a disk with %d bounces", boosted, n)
			}
		}
		if len(seen) != 4 {
			t.Errorf("boosted %v: only %d different numbers of bounces", boosted, len(seen))
		}
	}
}

func TestKindStateSurvivesTheNetwork(t *testing.T) {
	w, err := NewWorld(loadPredictorMap(t), 5)
	if err != nil {
		t.Fatal(err)
	}
	pl := w.AddPlayer("tester", DefaultTankClass, "", 0)
	w.respawn(pl)
	type state struct {
		bounces, turns int
		power, life    float32
		target         *Body
	}
	usual := state{power: damageGauss, life: 1}
	special := map[Kind]state{
		KindDisk:      {bounces: 11, turns: 4, power: damageGauss, life: 1},
		KindGaussRay:  {power: 37.5, life: 1},
		KindFireSpark: {power: damageGauss, life: 0.25},
		KindRocket:    {power: damageGauss, life: 1, target: pl.Tank()},
		KindBFGCore:   {power: damageGauss, life: 1, target: pl.Tank()},
	}
	for kind := range trailDensity {
		want, ok := special[kind]
		if !ok {
			want = usual
		}
		sent := &Projectile{Kind: kind, bounces: want.bounces, turns: want.turns, power: want.power, life: want.life, target: want.target}
		taken := &Projectile{Kind: kind, power: usual.power, life: usual.life}
		taken.setKindState(w, sent.KindState())
		if got := (state{taken.bounces, taken.turns, taken.power, taken.life, taken.target}); got != want {
			t.Errorf("kind %d: got %+v, want %+v", kind, got, want)
		}
	}
}

func TestFireLeavesNoTraces(t *testing.T) {
	p, _ := predictTank(t, KindAutoCannon)
	p.Sync(1, nil, Control{Attack: true}, 0)
	seed, now := p.w.seed, p.w.time
	p.fire(p.own.tank.weapon, now+0.01)
	if len(p.w.projectiles) != 1 || len(p.TakeEvents()) != 1 {
		t.Fatal("no shot")
	}
	if p.w.seed != seed || p.w.time != now || len(p.w.events) != 0 {
		t.Errorf("seed %d, time %v, %d events are left", p.w.seed, p.w.time, len(p.w.events))
	}
}

func TestRefusedShotDoesNotHideTheNext(t *testing.T) {
	p, s := predictTank(t, KindPlasma)
	fire := func(tick uint64) int {
		p.Set(s)
		p.Sync(tick, nil, Control{Attack: false}, 0)
		p.Step(Control{Attack: true})
		return len(p.TakeEvents())
	}
	if n := fire(1); n != 1 {
		t.Fatalf("%d shots", n)
	}
	p.Set(s)
	p.Sync(10, nil, Control{Attack: false}, 0)
	p.Step(Control{})
	if n := len(p.Shots()); n != 0 {
		t.Errorf("%d projectiles that the server does not have", n)
	}
	if n := fire(4); n != 0 {
		t.Errorf("a shifted shot is reported %d times more", n)
	}
	if n := fire(20); n != 1 {
		t.Errorf("a real shot after a refused one is reported %d times", n)
	}
	s.ShotSerial = 1
	if n := fire(40); n != 1 {
		t.Errorf("the next shot is reported %d times", n)
	}
}

func TestEventsKnowTheOwner(t *testing.T) {
	w, err := NewWorld(loadPredictorMap(t), 5)
	if err != nil {
		t.Fatal(err)
	}
	pl := w.AddPlayer("tester", DefaultTankClass, "", 0)
	w.respawn(pl)
	gun, err := w.Create("weap_plazma", pl.Tank().Pos)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.Equip(pl.Tank(), gun.(*Pickup)); err != nil {
		t.Fatal(err)
	}
	w.SetControl(pl, Control{Attack: true})
	w.Step()
	found := 0
	for _, e := range w.TakeEvents() {
		if e.Type == EventShoot || e.Type == EventLaunch {
			found++
			if e.Player != pl.ID {
				t.Errorf("event %d of player %d", e.Type, e.Player)
			}
		}
	}
	if found != 2 {
		t.Errorf("%d events", found)
	}
}

func TestReloadIsReportedAfterTheSeries(t *testing.T) {
	const ticks = 720
	for _, c := range []struct {
		class   string
		boosted bool
		series  uint32
		reload  float32
	}{
		{"weap_autocannon", false, 30, 3.7},
		{"weap_autocannon", true, 0, 0},
		{"weap_rockets", false, 6, 2},
		{"weap_rockets", true, 0, 0},
		{"weap_bfg", false, 0, 0},
		{"weap_bfg", true, 0, 0},
		{"weap_cannon", false, 0, 0},
	} {
		name := c.class
		if c.boosted {
			name += ", boosted"
		}
		t.Run(name, func(t *testing.T) {
			w, _, pl := armed(t, c.class, c.boosted, false)
			var shots, reloads uint32
			for tick := range ticks {
				w.SetControl(pl, Control{Attack: tick/40%4 != 3})
				w.Step()
				tank := pl.Tank()
				tank.Health, tank.HealthMax = 1e6, 1e6
				for _, e := range w.TakeEvents() {
					switch e.Type {
					case EventShoot:
						shots++
					case EventReload:
						reloads++
						want := Event{Type: EventReload, Kind: tank.State().Weapon, ID: tank.ID, Shot: reloads * c.series, Value: c.reload, Pos: e.Pos, Player: pl.ID}
						if e != want || shots != e.Shot || e.Pos.Sub(tank.Pos).Len() > 10 {
							t.Errorf("after %d shots: %+v, want %+v", shots, e, want)
						}
					}
				}
			}
			var want uint32
			if c.series != 0 {
				want = shots / c.series
			}
			if shots < 5 || reloads != want || c.series != 0 && reloads == 0 {
				t.Errorf("%d reloads after %d shots, want %d", reloads, shots, want)
			}
		})
	}
}

func TestPredictedReloadIsReportedOnce(t *testing.T) {
	const lag, ticks = 9, 400
	w, p, pl := armed(t, "weap_autocannon", false, false)
	attack := Control{Attack: true}
	type snapshot struct {
		tank  BodyState
		shots []ShotState
	}
	history := make([]snapshot, ticks+1)
	real := 0
	for tick := 1; tick <= ticks; tick++ {
		w.SetControl(pl, attack)
		w.Step()
		tank := pl.Tank()
		tank.Health, tank.HealthMax = 1e6, 1e6
		history[tick] = snapshot{w.State(tank), ownShotStates(w, pl)}
		for _, e := range w.TakeEvents() {
			if e.Type == EventReload {
				real++
			}
		}
	}
	var reloads []Event
	for now := 1; now+lag <= ticks; now++ {
		from := history[now]
		p.Set(from.tank)
		p.Own(from.tank.ID)
		p.Sync(uint64(now), from.shots, attack, from.tank.Reload)
		for range lag {
			p.Step(attack)
			for _, e := range p.TakeEvents() {
				if e.Type == EventReload {
					reloads = append(reloads, e)
				}
			}
		}
	}
	if real != 1 || len(reloads) != 1 {
		t.Fatalf("%d reloads are predicted, the server has %d", len(reloads), real)
	}
	if e := reloads[0]; e.Shot != 30 || e.Value != 3.7 {
		t.Errorf("reload %+v", e)
	}
}
