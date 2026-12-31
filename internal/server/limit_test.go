package server

import (
	"github.com/coder/websocket"
	"log/slog"
	"net/http"
	"net/netip"
	"os"
	"slices"
	"testing"
	"time"
	"tzod/internal/sim"

	"tzod/internal/protocol"
	"tzod/internal/script"
)

func TestSpectatorChat(t *testing.T) {
	data := os.DirFS("../../data")
	code, err := os.ReadFile("../../data/campaign/Demo.lua")
	if err != nil {
		t.Fatal(err)
	}
	m, err := NewMatch(Config{MaxPlayers: 4, StartScenario: func() (Scenario, error) {
		return script.StartScenario(string(code), data, 1, slog.New(slog.DiscardHandler))
	}})
	if err != nil {
		t.Fatal(err)
	}
	c := newClient(protocol.Hello{Nick: "early"})
	if err := m.addClient(c); err != nil {
		t.Fatal(err)
	}
	if c.player != nil {
		t.Fatal("the scenario has a player at once, the test checks nothing")
	}
	c.addChat("hello")
	m.step()
	for len(c.out) > 0 {
		msg, err := protocol.Decode(<-c.out)
		if chat, ok := msg.(*protocol.Chat); err != nil || ok {
			t.Errorf("got %+v, %v", chat, err)
		}
	}
}

func TestSilentConnectionsAreLimited(t *testing.T) {
	t.Parallel()
	s := start(t, 2)
	ctx := testContext(t)
	var open []*websocket.Conn
	for range maxWaiting {
		ws, _, err := websocket.Dial(ctx, s.url, nil)
		if err != nil {
			t.Fatal(err)
		}
		defer ws.CloseNow()
		open = append(open, ws)
	}
	_, answer, err := websocket.Dial(ctx, s.url, nil)
	if err == nil || answer == nil || answer.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("one more connection: %v, %v", answer, err)
	}
	open[0].CloseNow()
	for ctx.Err() == nil {
		if ws, _, err := websocket.Dial(ctx, s.url, nil); err == nil {
			ws.CloseNow()
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Error("the place is not free again")
}

func TestGateCountsAddresses(t *testing.T) {
	const each = 8
	g := newGate(3*each, each)
	var leaves []func()
	enter := func(address string, want bool) {
		t.Helper()
		leave, ok := g.enter(placeOf(netip.MustParseAddr(address)))
		if ok != want {
			t.Errorf("%s: got %v", address, ok)
		}
		if ok {
			leaves = append(leaves, leave)
		}
	}
	for range each {
		enter("192.0.2.1", true)
		enter("2001:db8:1:2::5", true)
	}
	enter("192.0.2.1", false)
	enter("::ffff:192.0.2.1", false)
	enter("2001:db8:1:2::6", false)
	enter("192.0.2.2", true)
	enter("2001:db8:1:3::5", true)
	leaves[0]()
	leaves[0]()
	enter("192.0.2.1", true)
	enter("192.0.2.1", false)
	for range each - 2 {
		leave, ok := g.enter(place{free: true})
		if !ok {
			t.Fatal("this computer is refused")
		}
		leaves = append(leaves, leave)
	}
	enter("192.0.2.3", false)
	for _, leave := range leaves {
		leave()
	}
	if g.total != 0 || len(g.byAddress) != 0 {
		t.Errorf("%d connections and %d addresses are left", g.total, len(g.byAddress))
	}
}

func TestMessageRate(t *testing.T) {
	now := time.Unix(1000, 0)
	honest := bucket{rate: messageRate, burst: messageBurst}
	for i := range 100 * sim.TickRate {
		now = now.Add(time.Second / sim.TickRate)
		if d := honest.delay(now); d != 0 {
			t.Fatalf("input %d waits for %v", i, d)
		}
	}
	for range 15 * sim.TickRate {
		if d := honest.delay(now); d != 0 {
			t.Fatalf("inputs after a stall wait for %v", d)
		}
	}
	flood, sent, end := bucket{rate: messageRate, burst: messageBurst}, 0, now.Add(10*time.Second)
	for ; now.Before(end); sent++ {
		now = now.Add(flood.delay(now))
	}
	if limit := messageBurst + 10*messageRate + 1; sent > limit {
		t.Errorf("%d messages in 10 seconds, want at most %d", sent, limit)
	}
}

func TestChatFloodIsDropped(t *testing.T) {
	c := newClient(protocol.Hello{})
	passed := 0
	for range 100 {
		c.addChat("spam")
		passed += len(c.takeChat())
	}
	if passed != chatBurst {
		t.Errorf("%d messages passed, want %d", passed, chatBurst)
	}
}

func TestStoppedScenarioIsRestarted(t *testing.T) {
	runs := 0
	m, err := NewMatch(Config{MaxPlayers: 4, Break: 100 * time.Millisecond, StartScenario: func() (Scenario, error) {
		runs++
		code := `loadmap("maps/dm1.tzod"); service("player_local", {nick="p"})`
		if runs == 1 {
			code += `; hog = {}; function grow() pushcmd(grow, 0); while true do hog[#hog + 1] = ("x"):rep(2e5) .. #hog end end; pushcmd(grow, 0.1)`
		}
		return script.StartScenario(code, os.DirFS("../../data"), 1, slog.New(slog.DiscardHandler))
	}})
	if err != nil {
		t.Fatal(err)
	}
	c := newClient(protocol.Hello{Nick: "p"})
	if err := m.addClient(c); err != nil {
		t.Fatal(err)
	}
	var got []string
	for range 60 {
		m.step()
		for len(c.out) > 0 {
			msg, err := protocol.Decode(<-c.out)
			if err != nil {
				t.Fatal(err)
			}
			switch msg.(type) {
			case *protocol.Welcome:
				got = append(got, "welcome")
			case *protocol.RoundEnd:
				got = append(got, "end")
			}
		}
	}
	if want := []string{"welcome", "end", "welcome"}; runs != 2 || !slices.Equal(got, want) || c.player == nil {
		t.Errorf("%d runs, messages %v, want %v", runs, got, want)
	}
}
