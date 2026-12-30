package client

import (
	"testing"

	"tzod/internal/protocol"
	"tzod/internal/sim"
)

func hearReloads(g *game) {
	g.assets.sounds.sounds = map[string][]int16{"pickup/ac_reload": {1}}
	g.assets.sounds.volume = 1
}

func TestOwnReloadIsHeardOnce(t *testing.T) {
	for name, c := range map[string]tickSession{
		"no lag":    {down: constant(0), up: constant(0)},
		"lag":       {down: constant(5), up: constant(4)},
		"both late": {down: jitter(1, 0, 12), up: jitter(2, 0, 12)},
		"boosted":   {down: constant(5), up: constant(4), boosted: true},
	} {
		t.Run(name, func(t *testing.T) {
			const magazine = 30
			heard := 0
			c.classes = []string{"weap_autocannon"}
			c.attack = func(tick int) bool { return tick > 60 && tick < 1000 }
			c.watch = func(g *game) {
				hearReloads(g)
				heard = len(g.assets.sounds.voices)
			}
			fired, _ := c.play(t, 1100)
			want := fired / magazine
			if c.boosted {
				want = 0
			}
			if fired < 2*magazine || heard != want {
				t.Errorf("%d reloads are heard after %d shots, want %d", heard, fired, want)
			}
		})
	}
}

func TestReloadSoundFollowsTheTank(t *testing.T) {
	const other = 8000
	type change func(g *game, tank *sim.BodyState) *protocol.Snapshot
	state := func(edit func(*sim.BodyState)) change {
		return func(_ *game, tank *sim.BodyState) *protocol.Snapshot {
			edit(tank)
			return &protocol.Snapshot{Bodies: []sim.BodyState{*tank}}
		}
	}
	for name, c := range map[string]struct {
		change  change
		stopped bool
	}{
		"move":           {state(func(s *sim.BodyState) { s.Pos.X += 300 }), false},
		"another weapon": {state(func(s *sim.BodyState) { s.Weapon = sim.KindPlasma }), true},
		"no weapon":      {state(func(s *sim.BodyState) { s.Weapon = 0 }), true},
		"booster":        {state(func(s *sim.BodyState) { s.Flags |= sim.FlagBooster }), true},
		"the same weapon again": {func(_ *game, tank *sim.BodyState) *protocol.Snapshot {
			return &protocol.Snapshot{
				Bodies: []sim.BodyState{*tank},
				Events: []sim.Event{{Type: sim.EventPickup, Kind: sim.KindAutoCannon, ID: 9000, Body: tank.ID, Pos: tank.Pos}},
			}
		}, true},
		"removal": {func(_ *game, tank *sim.BodyState) *protocol.Snapshot {
			return &protocol.Snapshot{Removed: []sim.Removed{{ID: tank.ID, Kind: sim.KindTank, Pos: tank.Pos}}}
		}, true},
	} {
		t.Run(name, func(t *testing.T) {
			g, tank := predictedGame(t)
			hearReloads(g)
			g.assets.sounds.listener = tank.Pos
			tank.ID, tank.PlayerID, tank.Weapon = other, 4, sim.KindAutoCannon
			show := func(s *protocol.Snapshot) {
				g.show(s)
				if b, ok := g.bodies[tank.ID]; ok {
					g.animateTank(tank.ID, b, sim.Step)
				}
			}
			show(&protocol.Snapshot{Tick: 101, Bodies: []sim.BodyState{tank}})
			show(&protocol.Snapshot{Tick: 102, Bodies: []sim.BodyState{tank}, Events: []sim.Event{
				{Type: sim.EventReload, Kind: sim.KindRockets, ID: tank.ID, Pos: tank.Pos, Value: 2},
				{Type: sim.EventReload, Kind: sim.KindAutoCannon, ID: tank.ID, Pos: tank.Pos, Value: 3.7},
			}})
			voices := g.assets.sounds.voices
			if len(voices) != 1 || voices[0].done || voices[0].loop {
				t.Fatalf("%d sounds of the reload", len(voices))
			}
			v := voices[0]
			near := v.left
			s := c.change(g, &tank)
			s.Tick = 104
			show(s)
			if v.done != c.stopped {
				t.Errorf("stopped %v, want %v", v.done, c.stopped)
			}
			if !c.stopped && v.left >= near {
				t.Errorf("volume %v far away, %v near", v.left, near)
			}
			if n := len(g.assets.sounds.voices); n != 1 {
				t.Errorf("%d sounds in the end", n)
			}
		})
	}
}
