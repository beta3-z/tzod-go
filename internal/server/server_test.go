package server

import (
	"context"
	"fmt"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"tzod/internal/mapfile"
	"tzod/internal/netclient"
	"tzod/internal/protocol"
	"tzod/internal/sim"
)

type testServer struct {
	url  string
	stop context.CancelFunc
	done chan struct{}
}

func loadMap(t *testing.T, name string) MapFile {
	t.Helper()
	data, err := os.ReadFile("../../data/maps/" + name + ".tzod")
	if err != nil {
		t.Fatal(err)
	}
	return MapFile{Name: name, Data: data}
}

func start(t *testing.T, maxPlayers int) testServer {
	t.Helper()
	return startConfig(t, Config{Maps: []MapFile{loadMap(t, "dm1")}, MaxPlayers: maxPlayers, Seed: 1})
}

func startConfig(t *testing.T, cfg Config) testServer {
	t.Helper()
	return startEntrance(t, cfg, NewEntrance(Access{}))
}

func startEntrance(t *testing.T, cfg Config, e *Entrance) testServer {
	t.Helper()
	m, err := NewMatch(cfg)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		m.Run(ctx)
	}()
	srv := httptest.NewServer(e.Handler(m))
	t.Cleanup(func() {
		cancel()
		<-done
		srv.Close()
	})
	return testServer{url: "ws" + strings.TrimPrefix(srv.URL, "http") + "/ws", stop: cancel, done: done}
}

func testContext(t *testing.T) context.Context {
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	t.Cleanup(cancel)
	return ctx
}

func dial(t *testing.T, s testServer, nick string) *netclient.Conn {
	t.Helper()
	c, err := netclient.Dial(testContext(t), s.url, "", protocol.Hello{Nick: nick})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return c
}

func waitFor[T protocol.Message](t *testing.T, c *netclient.Conn, what string, ok func(T) bool) T {
	t.Helper()
	ctx := testContext(t)
	for {
		m, err := c.Read(ctx)
		if err != nil {
			t.Fatalf("waiting for %s: %v", what, err)
		}
		if m, match := m.(T); match && ok(m) {
			return m
		}
	}
}

func tankOf(s *protocol.Snapshot, player uint32) *sim.BodyState {
	for i := range s.Bodies {
		if s.Bodies[i].PlayerID == player {
			return &s.Bodies[i]
		}
	}
	return nil
}

func TestDriveOverNetwork(t *testing.T) {
	t.Parallel()
	s := start(t, 4)
	driver, watcher := dial(t, s, "driver"), dial(t, s, "watcher")
	if driver.Welcome.Map != "dm1" || driver.Welcome.TickRate != sim.TickRate {
		t.Errorf("bad welcome: %+v", driver.Welcome)
	}
	id := driver.Welcome.PlayerID
	hasTank := func(s *protocol.Snapshot) bool { return tankOf(s, id) != nil }
	from := tankOf(waitFor(t, watcher, "tank", hasTank), id).Pos

	in := protocol.Input{Seq: 5, Control: sim.Control{Gas: 1, Steering: sim.Vec2{X: 1}}}
	if err := driver.SendInput(testContext(t), in); err != nil {
		t.Fatal(err)
	}
	waitFor(t, driver, "input confirmation", func(s *protocol.Snapshot) bool { return s.InputSeq == 5 })
	waitFor(t, watcher, "movement", func(s *protocol.Snapshot) bool {
		b := tankOf(s, id)
		return b != nil && b.Pos.Sub(from).Len() > 20
	})
}

func TestPlayerLeaves(t *testing.T) {
	t.Parallel()
	s := start(t, 4)
	stays, leaves := dial(t, s, "stays"), dial(t, s, "  \x00leaves\n")
	both := waitFor(t, stays, "both players", func(p *protocol.Players) bool { return len(p.Players) == 2 })
	if both.Players[1].Nick != "leaves" {
		t.Errorf("nick %q is not cleaned", both.Players[1].Nick)
	}
	id := leaves.Welcome.PlayerID
	tank := tankOf(waitFor(t, stays, "tank", func(s *protocol.Snapshot) bool { return tankOf(s, id) != nil }), id).ID
	go leaves.Close()

	waitFor(t, stays, "tank removal", func(s *protocol.Snapshot) bool {
		for _, r := range s.Removed {
			if r.ID == tank {
				return !r.Destroyed
			}
		}
		return false
	})
}

func TestServerFull(t *testing.T) {
	t.Parallel()
	s := start(t, 1)
	first := dial(t, s, "first")
	_, err := netclient.Dial(testContext(t), s.url, "", protocol.Hello{Nick: "second"})
	if err == nil || !strings.Contains(err.Error(), errFull.Error()) {
		t.Fatalf("got error %v, want %v", err, errFull)
	}
	first.Close()
	for ctx := testContext(t); ; time.Sleep(20 * time.Millisecond) {
		c, err := netclient.Dial(ctx, s.url, "", protocol.Hello{Nick: "third"})
		if err == nil {
			c.Close()
			return
		}
		if ctx.Err() != nil {
			t.Fatal(err)
		}
	}
}

func TestBadClientsAreRefused(t *testing.T) {
	t.Parallel()
	s := start(t, 4)
	good := dial(t, s, "good")
	for name, first := range map[string][]byte{
		"garbage":       {250, 1, 2, 3},
		"wrong message": protocol.Encode(&protocol.Input{}),
		"wrong version": protocol.Encode(&protocol.Hello{Version: protocol.Version + 1}),
		"huge":          make([]byte, 100_000),
	} {
		ctx := testContext(t)
		ws, _, err := websocket.Dial(ctx, s.url, nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := ws.Read(ctx); err != nil {
			t.Fatal(err)
		}
		if err := ws.Write(ctx, websocket.MessageBinary, first); err != nil {
			t.Fatal(err)
		}
		if _, _, err := ws.Read(ctx); err == nil || ctx.Err() != nil {
			t.Errorf("%s: client is not disconnected: %v", name, err)
		}
		ws.CloseNow()
	}
	waitFor(t, good, "snapshot after bad clients", func(*protocol.Snapshot) bool { return true })
}

func TestStopDisconnectsPlayers(t *testing.T) {
	t.Parallel()
	s := start(t, 4)
	c := dial(t, s, "a")
	s.stop()
	ctx := testContext(t)
	for {
		if _, err := c.Read(ctx); err != nil {
			if ctx.Err() != nil {
				t.Fatal("still connected after the match has ended")
			}
			return
		}
	}
}

func TestRoundsChange(t *testing.T) {
	t.Parallel()
	s := startConfig(t, Config{
		Maps: []MapFile{loadMap(t, "dm1"), loadMap(t, "dm2")}, MaxPlayers: 2, Bots: 3,
		Difficulty: sim.Medium, TimeLimit: 3 * time.Second, Break: time.Second, Night: true, Seed: 5,
	})
	c := dial(t, s, "a")
	if w := c.Welcome; w.TimeLimit != 3 || !w.Night || len(w.Items) == 0 {
		t.Errorf("bad welcome %+v", w)
	}
	waitFor(t, c, "players", func(p *protocol.Players) bool { return len(p.Players) == 4 && p.Players[0].Bot })
	waitFor(t, c, "end of the round", func(*protocol.RoundEnd) bool { return true })
	next := waitFor(t, c, "next round", func(*protocol.Welcome) bool { return true })
	if next.Map != "dm2" || next.Tick != 0 {
		t.Errorf("next round is on %q at tick %d", next.Map, next.Tick)
	}
	waitFor(t, c, "tank", func(s *protocol.Snapshot) bool { return tankOf(s, next.PlayerID) != nil })
}

func TestChat(t *testing.T) {
	t.Parallel()
	s := start(t, 4)
	a, b := dial(t, s, "a"), dial(t, s, "b")
	if err := a.SendChat(testContext(t), "  привет\x07 "); err != nil {
		t.Fatal(err)
	}
	msg := waitFor(t, b, "chat", func(*protocol.Chat) bool { return true })
	if msg.Text != "привет" || msg.PlayerID != a.Welcome.PlayerID {
		t.Errorf("got %+v", msg)
	}
}

func TestInputsAreAppliedInOrder(t *testing.T) {
	c := newClient(protocol.Hello{})
	for _, seq := range []uint32{1, 2, 2, 1, 3} {
		c.addInput(protocol.Input{Seq: seq})
	}
	for _, want := range []uint32{1, 2, 3, 3} {
		if got := c.nextInput().Seq; got != want {
			t.Errorf("got input %d, want %d", got, want)
		}
	}
	for seq := range uint32(100) {
		c.addInput(protocol.Input{Seq: seq + 4})
	}
	if got := c.nextInput().Seq; got != 100 {
		t.Errorf("after a flood got input %d, want 100", got)
	}
}

func TestSlowClientIsDropped(t *testing.T) {
	m, err := NewMatch(Config{Maps: []MapFile{loadMap(t, "dm1")}, MaxPlayers: 4, Seed: 1})
	if err != nil {
		t.Fatal(err)
	}
	if err := m.addClient(newClient(protocol.Hello{Nick: "stuck"})); err != nil {
		t.Fatal(err)
	}
	for range (sendQueue + 2) * snapshotEvery {
		m.step()
	}
	if len(m.clients) != 0 || len(m.world.Players()) != 0 {
		t.Errorf("stuck client is still in the match")
	}
}

func TestTeamsAndRoster(t *testing.T) {
	m, err := NewMatch(Config{Maps: []MapFile{loadMap(t, "dm1")}, MaxPlayers: 4, Bots: 9, Seed: 1, Roster: []Bot{
		{Nick: "friend", Skin: "blue", Team: 2, Difficulty: sim.Hard}, {Nick: "enemy", Class: "heavy", Team: 9},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if err := m.addClient(newClient(protocol.Hello{Nick: "me", Team: 2})); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, p := range m.world.Players() {
		got = append(got, fmt.Sprintf("%s %d %v %s", p.Nick, p.Team, p.IsBot(), p.Class))
	}
	want := []string{"friend 2 true default", "enemy 5 true heavy", "me 2 false default"}
	if !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

type armFirst struct{ w *sim.World }

func (s armFirst) Step() {
	tank := s.w.Players()[0].Tank()
	if tank == nil || tank.State().Weapon != 0 {
		return
	}
	if gun, err := s.w.Create("weap_plazma", tank.Pos); err == nil {
		s.w.Equip(tank, gun.(*sim.Pickup))
	}
}
func (armFirst) TakeMessages() []string { return nil }
func (armFirst) Close()                 {}

func TestWelcomeHidesPredictionOfOthers(t *testing.T) {
	s := startConfig(t, Config{
		Maps: []MapFile{loadMap(t, "dm1")}, MaxPlayers: 2, Seed: 1,
		StartScripts: func(w *sim.World, _ *mapfile.Map) (Scripts, error) { return armFirst{w}, nil },
	})
	first := dial(t, s, "first")
	if err := first.SendInput(testContext(t), protocol.Input{Seq: 1, Control: sim.Control{Attack: true}}); err != nil {
		t.Fatal(err)
	}
	me := first.Welcome.PlayerID
	waitFor(t, first, "own shot", func(s *protocol.Snapshot) bool {
		tank := tankOf(s, me)
		return tank != nil && tank.ShotSerial > 0 && tank.ProjSerial > 0
	})
	second := dial(t, s, "second")
	found := false
	for _, b := range second.Welcome.Bodies {
		if b.PlayerID != me {
			continue
		}
		found = true
		if b.Weapon == 0 || b.Shots != 0 || b.Reload != 0 || b.ShotSerial != 0 || b.ProjSerial != 0 {
			t.Errorf("another player gets %+v", b)
		}
	}
	if !found {
		t.Error("the tank of the first player is not in the welcome")
	}
}
