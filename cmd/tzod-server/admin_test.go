package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"tzod/internal/admin"
	"tzod/internal/netclient"
	"tzod/internal/protocol"
	"tzod/internal/server"
)

func openAdmin(t *testing.T) (game, page string, log *bytes.Buffer) {
	t.Helper()
	log = &bytes.Buffer{}
	cfg := server.Config{Log: slog.New(slog.DiscardHandler)}
	opt := options{addr: "localhost:0", rooms: 3, mostRooms: 5, admin: t.TempDir(), state: t.TempDir()}
	opt.access.Proxies, _ = parseProxies("127.0.0.1,::1")
	if err := os.WriteFile(filepath.Join(opt.admin, "index.html"), []byte("the page"), 0o600); err != nil {
		t.Fatal(err)
	}
	store, err := openStore(opt, cfg.Log)
	if err != nil {
		t.Fatal(err)
	}
	g, err := newRooms(opt, os.DirFS("../../data"), "", cfg)
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(t.Context())
	ended := make(chan struct{})
	go func() { defer close(ended); g.run(ctx) }()
	e := server.NewEntrance(opt.access)
	srv := httptest.NewServer(withAdmin(opt, store, g.(rooms).Lobby, e, slog.New(slog.NewTextHandler(log, nil)), g.open(e)))
	t.Cleanup(func() { stop(); <-ended; srv.Close() })
	return "ws" + strings.TrimPrefix(srv.URL, "http") + "/ws", srv.URL + "/" + store.Path() + "/", log
}

func TestAdministratorSeesAndActs(t *testing.T) {
	t.Parallel()
	url, page, log := openAdmin(t)
	p := arrive(t, url, protocol.Hello{Nick: "Player"})
	p.order(protocol.Order{Action: protocol.ActCreate, Settings: protocol.RoomSettings{Map: 3, Bots: 1}})
	room := until(p, "room", anything[*protocol.Room])
	p.order(protocol.Order{Action: protocol.ActStart})
	until(p, "game", anything[*protocol.Welcome])

	look := func() (s admin.State) {
		t.Helper()
		r, err := http.Get(page + "api/state")
		if err != nil {
			t.Fatal(err)
		}
		defer r.Body.Close()
		if err := json.NewDecoder(r.Body).Decode(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	act := func(path, body string) {
		t.Helper()
		r, err := http.NewRequest("POST", page+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-Forwarded-For", "203.0.113.9")
		got, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer got.Body.Close()
		if text, _ := io.ReadAll(got.Body); got.StatusCode != http.StatusNoContent {
			t.Fatalf("%s: %d %s", path, got.StatusCode, text)
		}
	}
	s := look()
	if len(s.Rooms) != 1 || len(s.Guests) != 1 || s.Limit != 3 || s.Most != 5 {
		t.Fatalf("got %+v", s)
	}
	if r := s.Rooms[0]; r.ID != room.ID || !r.Playing || r.Owner != protocol.Marked("Player", p.guest) || r.Map == "" {
		t.Errorf("room %+v", r)
	}
	if g := s.Guests[0]; g.ID != p.guest || g.Room != room.ID || g.Address != "127.0.0.1" {
		t.Errorf("player %+v", g)
	}

	act("api/announce", `{"text":"Restart soon"}`)
	until(p, "announcement", func(m *protocol.Announcement) bool { return m.Text == "Restart soon" })
	act("api/rooms/"+itoa(room.ID)+"/close", `{}`)
	until(p, "message", func(m *protocol.Notice) bool { return m.Text == protocol.ClosedByAdmin })
	act("api/shut", `{"shut":true}`)
	if _, err := netclient.Dial(t.Context(), url, "", protocol.Hello{Nick: "New"}); err == nil || !strings.Contains(err.Error(), protocol.NobodyNew) {
		t.Errorf("a new player gets %v", err)
	}
	act("api/limit", `{"rooms":5}`)
	act("api/guests/"+itoa(p.guest)+"/remove", `{}`)
	for {
		if _, err := p.Read(p.ctx); err != nil {
			if !strings.Contains(err.Error(), protocol.RemovedByAdmin) {
				t.Errorf("the removed player gets %v", err)
			}
			break
		}
	}
	if s := look(); s.Limit != 5 || !s.Shut || len(s.Rooms) != 0 || len(s.Guests) != 0 {
		t.Errorf("got %+v", s)
	}
	if n := strings.Count(log.String(), "remote=203.0.113.9"); n != 5 {
		t.Errorf("%d actions in the log:\n%s", n, log)
	}
}

func itoa(n uint32) string { b, _ := json.Marshal(n); return string(b) }

func TestAdminPageNeedsRoomsAndFiles(t *testing.T) {
	dir := t.TempDir()
	log := slog.New(slog.DiscardHandler)
	if _, err := openStore(options{addr: "localhost:1", admin: dir, state: t.TempDir(), rooms: 1}, log); err == nil {
		t.Error("a page without files is accepted")
	}
	os.WriteFile(filepath.Join(dir, "index.html"), nil, 0o600)
	if _, err := openStore(options{addr: "localhost:1", admin: dir, state: t.TempDir()}, log); err == nil {
		t.Error("a page without rooms is accepted")
	}
	if _, err := openStore(options{addr: ":1", admin: dir, state: t.TempDir(), rooms: 1}, log); err == nil || !strings.Contains(err.Error(), "HTTPS") {
		t.Errorf("a page open to the network without HTTPS: %v", err)
	}
	for addr, want := range map[string]bool{"localhost:80": true, "127.0.0.1:80": true, "[::1]:80": true, ":80": false, "0.0.0.0:80": false, "example.com:80": false, "x": false} {
		if local(addr) != want {
			t.Errorf("%s is not %v", addr, want)
		}
	}
}

func TestNumberOfRoomsIsNotNegative(t *testing.T) {
	for _, opt := range []options{{addr: "localhost:0", rooms: -1}, {addr: "localhost:0", rooms: -1, admin: t.TempDir(), state: t.TempDir()}} {
		if err := run(opt, "../../data", "", server.Config{Log: slog.New(slog.DiscardHandler)}); err == nil || !strings.Contains(err.Error(), "-rooms") {
			t.Errorf("admin %q: %v", opt.admin, err)
		}
	}
}

func TestSeatsOfAnAddressAreNotNegative(t *testing.T) {
	for in, want := range map[string]int{"0": server.UnlimitedSeats, "1": 1, "64": 64} {
		if got, err := parseSeats(in); got != want || err != nil {
			t.Errorf("%q: %d, %v", in, got, err)
		}
	}
	for _, in := range []string{"-1", "", "x"} {
		if got, err := parseSeats(in); err == nil {
			t.Errorf("%q is accepted as %d", in, got)
		}
	}
}

func TestPlainAddress(t *testing.T) {
	for in, want := range map[string]string{"1.2.3.4/32": "1.2.3.4", "2001:db8::/64": "2001:db8::/64", "": ""} {
		if got := plainAddress(in); got != want {
			t.Errorf("%q: %q", in, got)
		}
	}
}
