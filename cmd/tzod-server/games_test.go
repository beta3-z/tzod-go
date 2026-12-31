package main

import (
	"context"
	"crypto/sha256"
	"log/slog"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"tzod/internal/mapfile"
	"tzod/internal/netclient"
	"tzod/internal/protocol"
	"tzod/internal/script"
	"tzod/internal/server"
	"tzod/internal/sim"
)

type player struct {
	*netclient.Conn
	t     *testing.T
	ctx   context.Context
	guest uint32
}

func openRooms(t *testing.T, cfg server.Config, seats int) string {
	t.Helper()
	cfg.Log = slog.New(slog.DiscardHandler)
	opt := options{rooms: 3}
	opt.access.SeatsPerAddress = seats
	g, err := newRooms(opt, os.DirFS("../../data"), "", cfg)
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(t.Context())
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		if err := g.run(ctx); err != nil {
			t.Error(err)
		}
	}()
	srv := httptest.NewServer(g.open(server.NewEntrance(opt.access)))
	t.Cleanup(func() { stop(); <-ended; srv.Close() })
	return "ws" + strings.TrimPrefix(srv.URL, "http") + "/ws"
}

func arrive(t *testing.T, url string, hello protocol.Hello) *player {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	t.Cleanup(cancel)
	c, err := netclient.Dial(ctx, url, "", hello)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	p := &player{Conn: c, t: t, ctx: ctx}
	p.guest = c.First.(*protocol.Session).Guest
	return p
}

func (p *player) order(o protocol.Order) {
	p.t.Helper()
	if err := p.Send(p.ctx, &o); err != nil {
		p.t.Fatal(err)
	}
}

func until[T protocol.Message](p *player, what string, ok func(T) bool) T {
	p.t.Helper()
	for {
		m, err := p.Read(p.ctx)
		if err != nil {
			p.t.Fatalf("waiting for %s: %v", what, err)
		}
		if m, match := m.(T); match && ok(m) {
			return m
		}
	}
}

func anything[T protocol.Message](T) bool { return true }

func TestGameOfARoom(t *testing.T) {
	t.Parallel()
	url := openRooms(t, server.Config{}, 0)
	owner, friend := arrive(t, url, protocol.Hello{Nick: "Owner", Class: "heavy"}), arrive(t, url, protocol.Hello{Nick: "Friend"})
	owner.order(protocol.Order{Action: protocol.ActCreate, Settings: protocol.RoomSettings{Map: 3, Seats: 4, Bots: 2, Minutes: 1, Heavy: true}})
	room := until(owner, "room", anything[*protocol.Room])
	friend.order(protocol.Order{Action: protocol.ActJoin, Target: room.ID})
	friend.order(protocol.Order{Action: protocol.ActReady, On: true})
	until(owner, "readiness", func(r *protocol.Room) bool { return len(r.Members) == 2 && r.Members[1].Ready })
	owner.order(protocol.Order{Action: protocol.ActStart})
	for _, p := range []*player{owner, friend} {
		w := until(p, "game", anything[*protocol.Welcome])
		if err := p.AskMap(p.ctx, w.MapHash); err != nil {
			t.Fatal(err)
		}
		m := until(p, "map", anything[*protocol.Map])
		if data, err := mapfile.Unpack(m.Packed); err != nil || sha256.Sum256(data) != w.MapHash {
			t.Errorf("a wrong map, %v", err)
		}
		list := until(p, "players", func(l *protocol.Players) bool { return len(l.Players) == 4 })
		found := false
		for _, x := range list.Players {
			found = found || x.Nick == protocol.Marked("Owner", owner.guest) && x.Class == "heavy"
		}
		if !found {
			t.Errorf("no owner in %+v", list.Players)
		}
	}
	friend.order(protocol.Order{Action: protocol.ActLeave})
	until(friend, "the end of the game", anything[*protocol.Outside])
	until(owner, "one player less", func(l *protocol.Players) bool { return len(l.Players) == 3 })
}

func TestQuickGame(t *testing.T) {
	t.Parallel()
	url := openRooms(t, server.Config{}, 0)
	first := arrive(t, url, protocol.Hello{Nick: "First", Class: "heavy"})
	first.order(protocol.Order{Action: protocol.ActQuick})
	until(first, "game", anything[*protocol.Welcome])
	list := until(first, "players", func(l *protocol.Players) bool { return len(l.Players) == quickTanks })
	for _, p := range list.Players {
		if p.Class != sim.DefaultTankClass {
			t.Errorf("%s has %q", p.Nick, p.Class)
		}
	}
	second := arrive(t, url, protocol.Hello{Nick: "Second"})
	second.order(protocol.Order{Action: protocol.ActQuick})
	humans := func(want int) func(l *protocol.Players) bool {
		return func(l *protocol.Players) bool {
			n := 0
			for _, p := range l.Players {
				if !p.Bot {
					n++
				}
			}
			return n == want && len(l.Players) == quickTanks
		}
	}
	until(first, "the second player instead of a bot", humans(2))
	until(second, "game", anything[*protocol.Welcome])
	second.Close()
	until(first, "a bot again", humans(1))
}

type failing struct{ world *sim.World }

func (f failing) Step() {
	for _, p := range f.world.Players() {
		if strings.HasPrefix(p.Nick, "Breaker") {
			panic("a mistake in a game")
		}
	}
}
func (failing) TakeMessages() []string { return nil }
func (failing) Close()                 {}

func TestFailedGameEndsOnlyItsRoom(t *testing.T) {
	t.Parallel()
	cfg := server.Config{StartScripts: func(w *sim.World, _ *mapfile.Map) (server.Scripts, error) { return failing{w}, nil }}
	url := openRooms(t, cfg, 0)
	calm, breaker := arrive(t, url, protocol.Hello{Nick: "Calm"}), arrive(t, url, protocol.Hello{Nick: "Breaker"})
	for _, p := range []*player{calm, breaker} {
		p.order(protocol.Order{Action: protocol.ActCreate})
		p.order(protocol.Order{Action: protocol.ActStart})
		until(p, "game", anything[*protocol.Welcome])
	}
	until(breaker, "the failure", func(n *protocol.Notice) bool { return n.Text == protocol.GameFailed })
	last := until(calm, "the other game", anything[*protocol.Snapshot]).Tick
	until(calm, "the other game goes on", func(s *protocol.Snapshot) bool { return s.Tick > last+60 })
	breaker.order(protocol.Order{Action: protocol.ActLeave})
	until(breaker, "the list of rooms", anything[*protocol.Rooms])
}

func TestReadyMapsArePlayedAtTheSameTime(t *testing.T) {
	t.Parallel()
	url := openRooms(t, server.Config{StartScripts: func(w *sim.World, m *mapfile.Map) (server.Scripts, error) {
		return script.StartMap(w, m, "", slog.New(slog.DiscardHandler))
	}}, 0)
	for range 3 {
		p := arrive(t, url, protocol.Hello{})
		p.order(protocol.Order{Action: protocol.ActCreate, Settings: protocol.RoomSettings{Map: 5, Bots: 4}})
		p.order(protocol.Order{Action: protocol.ActStart})
		until(p, "game", func(s *protocol.Snapshot) bool { return s.Tick > 60 })
	}
}

func TestReasonOfTheEndReachesThePlayer(t *testing.T) {
	t.Parallel()
	url := openRooms(t, server.Config{}, 0)
	for range 40 {
		first := arrive(t, url, protocol.Hello{Nick: "First"})
		second := arrive(t, url, protocol.Hello{Nick: "Second", Token: first.First.(*protocol.Session).Token})
		for {
			if _, err := first.Read(first.ctx); err != nil {
				if !strings.Contains(err.Error(), protocol.OtherPlace) {
					t.Fatalf("got %v", err)
				}
				break
			}
		}
		second.Close()
	}
}
