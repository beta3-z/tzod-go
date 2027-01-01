package client

import (
	"testing"

	"tzod/internal/protocol"
	"tzod/internal/sim"
)

func TestTanksFallSilentAfterTheRound(t *testing.T) {
	g, own := predictedGame(t)
	g.assets.sounds.sounds = map[string][]int16{"pickup/MinigunFire": {1}, "pickup/b_loop": {1}, "pickup/tower_rotate": {1}, "projectiles/rocketfly": {1}}
	own.Weapon, own.Flags, own.AimSpeed = sim.KindMinigun, sim.FlagFiring|sim.FlagBooster, 3
	foe := own
	foe.ID, foe.PlayerID, foe.Pos = 7001, 4, sim.Vec2{X: 400, Y: 200}
	rocket := protocol.Projectile{ID: 9000, Owner: 4, Kind: sim.KindRocket, Pos: foe.Pos, Velocity: sim.Vec2{X: 10}}
	g.event(sim.Event{Type: sim.EventLaunch, Kind: sim.KindRocket, ID: rocket.ID, Player: 4, Pos: foe.Pos})
	for tick := uint64(102); tick <= 160; tick += 2 {
		g.receive(&protocol.Snapshot{Tick: tick, Bodies: []sim.BodyState{own, foe}, Projectiles: []protocol.Projectile{rocket}})
		g.control(sim.Control{Attack: true})
		g.step()
		g.step()
	}
	for _, id := range []uint32{own.ID, foe.ID} {
		if v := g.tanks[id]; v == nil || v.fire == nil || v.turn == nil || v.boost == nil {
			t.Fatalf("tank %d does not shoot before the end", id)
		}
	}
	if g.shots[rocket.ID] == nil || g.shots[rocket.ID].voice == nil {
		t.Fatal("the rocket is not heard before the end")
	}

	g.finish()
	serial := g.own.ShotSerial
	for range 2 * sim.TickRate {
		if in := g.control(sim.Control{Attack: true, Gas: 1}); in.Control != (sim.Control{}) {
			t.Fatalf("the tank still gets %+v", in.Control)
		}
		g.step()
	}
	if g.own.ShotSerial != serial {
		t.Error("the own tank shoots after the end")
	}
	for _, id := range []uint32{own.ID, foe.ID} {
		if v := g.tanks[id]; v.fire != nil || v.turn != nil || v.boost != nil {
			t.Errorf("tank %d is still heard", id)
		}
		if g.bodyNow(g.bodies[id]).Flags&sim.FlagFiring != 0 {
			t.Errorf("tank %d still has fire at its gun", id)
		}
	}
	if s := g.shots[rocket.ID]; s != nil && s.voice != nil {
		t.Error("the rocket that stands in the air is still heard")
	}
}
