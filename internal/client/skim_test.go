package client

import (
	"testing"

	"tzod/internal/sim"
)

func TestShotsLeaveWakesOnWater(t *testing.T) {
	fly := func(kind sim.Kind, from, to sim.Vec2, parts int) *game {
		g := wetGame(t)
		v := &shot{pos: from, kind: kind}
		for i := range parts {
			g.extend(v, from.Add(to.Sub(from).Mul(float32(i+1)/float32(parts))), 0)
		}
		return g
	}
	left, right := sim.Vec2{X: 20, Y: 130}, sim.Vec2{X: 330, Y: 130}
	shell := fly(sim.KindTankBullet, left, right, 12)
	p := &shell.pool
	if p.energy() == 0 {
		t.Fatal("a shell leaves no wake")
	}
	if !p.frothy.Empty() || len(shell.drops) != 0 {
		t.Error("a shell leaves more than a wave")
	}
	for i, h := range p.level {
		if h != 0 && !p.wet[i] {
			t.Fatal("a wave on dry land")
		}
	}
	if slow, fast := p.energy(), fly(sim.KindTankBullet, left, right, 3).pool.energy(); fast < slow*0.7 || fast > slow*1.4 {
		t.Errorf("the wake depends on the number of frames: %v and %v", slow, fast)
	}
	if light := fly(sim.KindBullet, left, right, 12).pool.energy(); light >= p.energy() {
		t.Error("a bullet stirs as much as a shell")
	}
	if dry := fly(sim.KindTankBullet, sim.Vec2{X: 20, Y: 20}, sim.Vec2{X: 330, Y: 20}, 12); dry.pool.energy() != 0 || len(dry.drops) != 0 {
		t.Error("a wake on dry land")
	}
}
