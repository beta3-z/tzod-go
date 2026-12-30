package server

import (
	"fmt"
	"math/rand/v2"
	"testing"

	"tzod/internal/protocol"
	"tzod/internal/sim"
)

type inputStream struct {
	delay func(tick int) int
	press func(tick int) sim.Control
}

func (s inputStream) play(ticks int) []protocol.Input {
	c := newClient(protocol.Hello{})
	arrivals := map[int][]protocol.Input{}
	applied := make([]protocol.Input, ticks)
	last := 0
	for tick := range ticks {
		in := protocol.Input{Seq: uint32(tick + 1)}
		if s.press != nil {
			in.Control = s.press(tick)
		}
		last = max(last, tick+s.delay(tick))
		arrivals[last] = append(arrivals[last], in)
		for _, in := range arrivals[tick] {
			c.addInput(in)
		}
		applied[tick] = c.nextInput()
	}
	return applied
}

func steady(int) int { return 3 }

func jittery(seed uint64) func(int) int {
	rnd := rand.New(rand.NewPCG(seed, 1))
	return func(int) int { return 2 + rnd.IntN(3) }
}

func stalled(from, length int, usual func(int) int) func(int) int {
	return func(tick int) int {
		if tick >= from && tick < from+length {
			return from + length - tick + usual(tick)
		}
		return usual(tick)
	}
}

func TestQueueDrainsAfterStall(t *testing.T) {
	const from, length, settled, ticks = 300, 12, 600, 1200
	for name, c := range map[string]struct {
		usual func(int) int
		most  int
	}{"steady": {steady, 3}, "jittery": {jittery(1), 4}} {
		applied := inputStream{delay: stalled(from, length, c.usual)}.play(ticks)
		merged := -sim.TickRate
		for tick := from + length + 10; tick < ticks; tick++ {
			step := applied[tick].Seq - applied[tick-1].Seq
			if step > 2 {
				t.Errorf("%s: %d inputs are applied at once in tick %d", name, step, tick)
			}
			if step == 2 {
				if tick-merged < sim.TickRate/3 {
					t.Errorf("%s: inputs are merged in ticks %d and %d", name, merged, tick)
				}
				merged = tick
			}
			if late := tick + 1 - int(applied[tick].Seq); tick > settled && late > c.most {
				t.Fatalf("%s: the input of tick %d is %d ticks late, want at most %d", name, tick, late, c.most)
			}
		}
	}
}

func TestReserveIsKeptWhileItIsNeeded(t *testing.T) {
	const warmUp, ticks = 60, 6000
	streams := map[string]func(int) int{
		"steady": steady,
		"late twice a second": func(tick int) int {
			if tick%30 == 0 {
				return 6
			}
			return 3
		},
	}
	for seed := range uint64(5) {
		streams[fmt.Sprintf("jittery, seed %d", seed)] = jittery(seed)
	}
	for name, delay := range streams {
		applied := inputStream{delay: delay}.play(ticks)
		for tick := warmUp; tick < ticks; tick++ {
			if step := applied[tick].Seq - applied[tick-1].Seq; step != 1 {
				t.Errorf("%s: tick %d applies %d new inputs", name, tick, step)
				break
			}
		}
	}
}

func TestNoPressIsLost(t *testing.T) {
	const from, length, ticks = 100, 13, 500
	for name, c := range map[string]sim.Control{"attack": {Attack: true}, "pickup": {Pickup: true}, "reload": {Reload: true}} {
		for at := from; at < from+300; at++ {
			applied := inputStream{delay: stalled(from, length, steady), press: func(tick int) sim.Control {
				if tick == at {
					return c
				}
				return sim.Control{Gas: float32(tick)}
			}}.play(ticks)
			pressed := 0
			for _, in := range applied {
				if in.Control.Attack == c.Attack && in.Control.Pickup == c.Pickup && in.Control.Reload == c.Reload {
					pressed++
				}
			}
			if pressed != 1 {
				t.Errorf("%s pressed in tick %d is applied %d times", name, at, pressed)
			}
		}
	}
}

func TestMergedInputTakesTheNewestValues(t *testing.T) {
	c := newClient(protocol.Hello{})
	c.addInput(protocol.Input{Seq: 1, Control: sim.Control{Attack: true, Light: true, Gas: 1, WeaponAngle: 1}})
	for seq := uint32(2); seq <= 5; seq++ {
		c.addInput(protocol.Input{Seq: seq, Control: sim.Control{Gas: -1, WeaponAngle: float32(seq)}})
	}
	want := protocol.Input{Seq: 2, Control: sim.Control{Attack: true, Gas: -1, WeaponAngle: 2}}
	if got := c.nextInput(); got != want {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestMergedPressIsNotHeldWithoutInputs(t *testing.T) {
	c := newClient(protocol.Hello{})
	for seq := uint32(1); seq <= 40; seq++ {
		c.addInput(protocol.Input{Seq: seq, Control: sim.Control{Attack: seq == 36}})
	}
	for tick, want := range []bool{true, false, false, false, false, false} {
		if got := c.nextInput().Control.Attack; got != want {
			t.Errorf("tick %d: attack %v, want %v", tick, got, want)
		}
	}
	c = newClient(protocol.Hello{})
	c.addInput(protocol.Input{Seq: 1, Control: sim.Control{Attack: true}})
	for tick := range 2 * sim.TickRate {
		if tick < sim.TickRate {
			c.addInput(protocol.Input{Seq: uint32(tick + 2), Control: sim.Control{Attack: tick < sim.TickRate-1}})
		}
		if got, want := c.nextInput().Control.Attack, tick < sim.TickRate; got != want {
			t.Fatalf("a drained queue, tick %d: attack %v, want %v", tick, got, want)
		}
	}
}

func TestReserveOfTheBreakDoesNotReachTheNextRound(t *testing.T) {
	const reserve, ticks = 3, 10
	m, err := NewMatch(Config{Maps: []MapFile{loadMap(t, "dm1")}, MaxPlayers: 4, Seed: 1})
	if err != nil {
		t.Fatal(err)
	}
	c := newClient(protocol.Hello{Nick: "tester"})
	if err := m.addClient(c); err != nil {
		t.Fatal(err)
	}
	pressed := sim.Control{Attack: true, Pickup: true, Gas: 1}
	seq := uint32(0)
	for range reserve {
		seq++
		c.addInput(protocol.Input{Seq: seq, Control: pressed})
	}
	m.breakLeft = ticks
	for range ticks {
		seq++
		c.addInput(protocol.Input{Seq: seq, Control: pressed})
		m.step()
	}
	if m.breakLeft > 0 {
		t.Fatal("the break is not over")
	}
	if got, want := c.nextInput(), (protocol.Input{Seq: seq}); got != want {
		t.Errorf("the round starts with %+v, want %+v", got, want)
	}
	c.addInput(protocol.Input{Seq: seq + 1, Control: pressed})
	if got := c.nextInput(); got.Seq != seq+1 || got.Control != pressed {
		t.Errorf("an input of the new round is applied as %+v", got)
	}
}

func TestPlayersSeeThePingOfEachOther(t *testing.T) {
	m, err := NewMatch(Config{Maps: []MapFile{loadMap(t, "dm1")}, MaxPlayers: 4, Bots: 1, Seed: 1})
	if err != nil {
		t.Fatal(err)
	}
	near, far := newClient(protocol.Hello{Nick: "near"}), newClient(protocol.Hello{Nick: "far"})
	for _, c := range []*client{near, far} {
		if err := m.addClient(c); err != nil {
			t.Fatal(err)
		}
	}
	lists := 0
	var last *protocol.Players
	play := func(seconds int, first uint32, farPing uint16) {
		lists = 0
		for tick := range uint32(seconds * sim.TickRate) {
			near.addInput(protocol.Input{Seq: first + tick, Ping: 16})
			far.addInput(protocol.Input{Seq: first + tick, Ping: farPing})
			m.step()
			for len(far.out) > 0 {
				<-far.out
			}
			for len(near.out) > 0 {
				msg, err := protocol.Decode(<-near.out)
				if err != nil {
					t.Fatal(err)
				}
				if list, ok := msg.(*protocol.Players); ok {
					last = list
					lists++
				}
			}
		}
	}
	check := func(want map[string]uint16) {
		t.Helper()
		for _, p := range last.Players {
			if !p.Bot && p.Ping != want[p.Nick] || p.Bot && p.Ping != 0 {
				t.Errorf("%s has ping %d, want %d", p.Nick, p.Ping, want[p.Nick])
			}
		}
	}
	play(2, 1, 150)
	check(map[string]uint16{"near": 16, "far": 150})
	play(1, 1000, 60000)
	check(map[string]uint16{"near": 16, "far": mostPing})
	if lists != 1 {
		t.Errorf("a changed ping is sent %d times in a second", lists)
	}
	if play(1, 2000, 60000); lists != 0 {
		t.Errorf("the same pings are sent %d times", lists)
	}
}

func TestPressInTheBreakDoesNotReachTheNextRound(t *testing.T) {
	m, err := NewMatch(Config{Maps: []MapFile{loadMap(t, "dm1")}, MaxPlayers: 4, Seed: 1})
	if err != nil {
		t.Fatal(err)
	}
	c := newClient(protocol.Hello{Nick: "tester"})
	if err := m.addClient(c); err != nil {
		t.Fatal(err)
	}
	const ticks = 60
	m.breakLeft = ticks
	for tick := range uint32(ticks) {
		c.addInput(protocol.Input{Seq: tick + 1, Control: sim.Control{Attack: tick == ticks/2}})
		m.step()
	}
	if m.breakLeft > 0 {
		t.Fatal("the break is not over")
	}
	c.addInput(protocol.Input{Seq: ticks + 1})
	if got := c.nextInput(); got.Control.Attack || got.Seq != ticks+1 {
		t.Errorf("the round starts with %+v", got)
	}
}
