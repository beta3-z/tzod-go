package client

import (
	"context"
	"crypto/sha256"
	"errors"
	"io/fs"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hajimehoshi/ebiten/v2"

	"tzod/internal/mapfile"
	"tzod/internal/netclient"
	"tzod/internal/protocol"
	"tzod/internal/server"
	"tzod/internal/sim"
)

func arena(t *testing.T, author string) []byte {
	t.Helper()
	m := &mapfile.Map{Attrs: map[string]mapfile.Value{
		"width": mapfile.Int(12), "height": mapfile.Int(12), "author": mapfile.Text(author),
		"on_init": mapfile.Text("error('a client must not run this')"),
	}, Objects: []mapfile.Object{mapfile.NewObject("respawn_point").With("x", mapfile.Float(100)).With("y", mapfile.Float(100))}}
	return must(m.Encode())
}

func serveGame(t *testing.T, cfg server.Config) string {
	t.Helper()
	match, err := server.NewMatch(cfg)
	if err != nil {
		t.Fatal(err)
	}
	go match.Run(t.Context())
	srv := httptest.NewServer(server.Handler(match))
	t.Cleanup(srv.Close)
	return "ws" + strings.TrimPrefix(srv.URL, "http") + "/ws"
}

func (v *visitor) wait(what string, ok func() bool) {
	v.t.Helper()
	for deadline := time.Now().Add(10 * time.Second); !ok(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			v.t.Fatalf("no %s, notice %q", what, v.a.notice)
		}
		v.a.receive()
	}
}

func TestUnknownMapsAreReceived(t *testing.T) {
	v := newVisitor(t)
	a := v.a
	address := serveGame(t, server.Config{
		Maps:       []server.MapFile{{Name: "secret arena", Data: arena(t, "a")}, {Name: "dm1", Data: arena(t, "b")}},
		MaxPlayers: 4, TimeLimit: time.Second, Break: 50 * time.Millisecond, Password: "key",
	})
	a.passwords = map[string]string{address: "key"}
	a.join(address)
	v.wait("game", func() bool { return a.game != nil })
	first := a.game
	if first.welcome.Map != "secret arena" || first.right-first.left != 12*block || a.menu != nil || a.wanted != nil {
		t.Errorf("map %q, width %v", first.welcome.Map, first.right-first.left)
	}
	v.wait("players", func() bool { return len(a.game.players) == 1 })
	v.wait("second round", func() bool { return a.game != first })
	if a.game.welcome.Map != "dm1" || a.game.right-a.game.left != 12*block || a.menu != nil {
		t.Errorf("map %q, width %v", a.game.welcome.Map, a.game.right-a.game.left)
	}
	if len(a.assets.received) != 2 {
		t.Errorf("%d maps are received", len(a.assets.received))
	}
	a.leave("")
	if a.assets.received != nil {
		t.Error("maps of the server stay after the game")
	}
	err := filepath.WalkDir(os.Getenv("HOME"), func(file string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && filepath.Ext(file) != ".json" {
			t.Errorf("a file is written: %s", file)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestHostileMapAnswers(t *testing.T) {
	good := arena(t, "a")
	for name, packed := range map[string][]byte{
		"refusal": nil, "garbage": []byte("garbage"), "another map": must(mapfile.Pack(good)),
	} {
		a := &app{assets: silent(), set: defaultSettings(), link: &link{out: make(chan protocol.Message, 4)}}
		a.shell = shell{ui: ui{assets: a.assets}, a: a}
		if err := a.message(&protocol.Map{Packed: must(mapfile.Pack(good))}); err == nil || a.assets.received != nil {
			t.Error("a map is taken without asking")
		}
		if err := a.message(&protocol.Welcome{Map: "x", MapHash: [32]byte{1}, TickRate: 60}); err != nil {
			t.Fatal(err)
		}
		if m, ok := (<-a.link.out).(*protocol.MapRequest); !ok || m.Hash != [32]byte{1} {
			t.Error("the map is not asked for")
		}
		if err := a.message(&protocol.Snapshot{}); err != nil {
			t.Errorf("a snapshot before the map: %v", err)
		}
		if err := a.message(&protocol.Map{Packed: packed}); err == nil || a.assets.received != nil {
			t.Errorf("%s is accepted", name)
		}
	}
	a := &app{assets: silent()}
	if err := a.message(&protocol.Welcome{Map: "../../etc/passwd", TickRate: 60}); err == nil {
		t.Error("a path outside is accepted")
	}
}

func TestPasswordIsTyped(t *testing.T) {
	v := newVisitor(t)
	a := v.a
	address := serveGame(t, server.Config{Maps: []server.MapFile{{Name: "arena", Data: arena(t, "a")}}, MaxPlayers: 4, Password: "key"})
	a.set.Address = address
	a.open((*shell).joinPage)
	a.home = (*shell).joinPage
	a.join(address)
	v.wait("refusal", func() bool { return a.link == nil })
	if !strings.Contains(a.notice, "needs a password") {
		t.Errorf("notice %q", a.notice)
	}
	v.press()
	a.shell.focus = "password"
	v.tick(input{typed: []rune("key")})
	v.press(ebiten.KeyEnter)
	v.wait("game", func() bool { return a.game != nil })
	a.leave("")
	for other, want := range map[string]string{address: "key", "example.com": ""} {
		if a.passwords[other] != want {
			t.Errorf("%s: password %q", other, a.passwords[other])
		}
	}
	a.saveSettings()
	if data := must(readStored(settingsNow)); strings.Contains(string(data), `"key"`) {
		t.Error("the password is saved")
	}
}

func TestHostileSnapshots(t *testing.T) {
	v := newVisitor(t)
	a := v.a
	data := must(fs.ReadFile(testData, "maps/dm1.tzod"))
	nan, inf := float32(math.NaN()), float32(math.Inf(1))
	refused := 0
	for _, x := range []float32{nan, inf, -inf, 1e30, -1e30, 1e5, 5000, 1, 0} {
		for kind := range sim.Kind(70) {
			a.game = nil
			p := sim.Vec2{X: x, Y: x}
			body := sim.BodyState{ID: uint32(kind), Kind: kind, PlayerID: 1, Pos: sim.Vec2{X: 200, Y: 200}, Dir: sim.Vec2{X: 1}, Weapon: kind,
				Health: x, HealthMax: 1, Velocity: p, Rotation: x, Aim: x, AimSpeed: x, Charge: x, Corner: 255, Flags: 255}
			if err := a.message(&protocol.Welcome{PlayerID: 1, TickRate: 60, Map: "dm1", MapHash: sha256.Sum256(data), Bodies: []sim.BodyState{body}}); err != nil {
				t.Fatal(err)
			}
			tick := uint64(0)
			send := func(s *protocol.Snapshot) {
				if tick += 8; a.game == nil {
					return
				}
				s.Tick = tick
				s.Bodies = append(s.Bodies, body)
				if a.message(s) != nil {
					refused++
					return
				}
				for range 8 {
					a.game.control(sim.Control{Gas: 1, Attack: true})
					a.game.step()
				}
				a.game.draw(v.screen)
			}
			for range 2 {
				send(&protocol.Snapshot{})
				send(&protocol.Snapshot{Projectiles: []protocol.Projectile{{ID: 1, Kind: kind, Pos: p, Velocity: p}}})
				send(&protocol.Snapshot{Projectiles: []protocol.Projectile{{ID: 1, Kind: kind, Velocity: sim.Vec2{X: 1}}}})
				send(&protocol.Snapshot{Events: []sim.Event{{Type: sim.EventType(kind), Kind: kind, ID: 1, Player: 1, Body: 1, Shot: 1, Pos: p, Dir: p, Value: x}}})
				send(&protocol.Snapshot{Items: []sim.ItemState{{ID: 9, Kind: kind, Pos: p, Dir: p, Visible: true}}, Removed: []sim.Removed{{ID: 1, Kind: kind, Pos: p}}})
				moved := body
				moved.Pos, moved.Dir = p, p
				send(&protocol.Snapshot{Bodies: []sim.BodyState{moved}})
			}
		}
	}
	if refused < 1000 {
		t.Errorf("only %d snapshots are refused", refused)
	}
}

func TestUsualMapsArePossible(t *testing.T) {
	a := silent()
	if err := a.findMaps(); err != nil {
		t.Fatal(err)
	}
	for _, name := range a.maps {
		data := must(a.readMap(name))
		world := must(sim.NewWorld(must(mapfile.Parse(data)), 1))
		w := &protocol.Welcome{TickRate: 60, Map: name, MapHash: sha256.Sum256(data)}
		world.Bodies(func(b *sim.Body) { w.Bodies = append(w.Bodies, b.State()) })
		for _, p := range world.Pickups() {
			w.Items = append(w.Items, p.State())
		}
		if _, err := newGame(a, w, 0); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestIdlePlayerDoesNotComeBack(t *testing.T) {
	v := newVisitor(t)
	a := v.a
	address := serveGame(t, server.Config{Maps: []server.MapFile{{Name: "arena", Data: arena(t, "a")}}, MaxPlayers: 4, IdleLimit: time.Second})
	a.join(address)
	v.wait("game", func() bool { return a.game != nil })
	v.wait("end", func() bool { return a.link == nil || a.retries > 0 })
	if a.retries > 0 || !strings.Contains(a.notice, protocol.Idle) {
		t.Errorf("attempt %d, notice %q", a.retries, a.notice)
	}
}

func TestBusyServerIsNotHurried(t *testing.T) {
	v := newVisitor(t)
	a := v.a
	match, err := server.NewMatch(server.Config{Maps: []server.MapFile{{Name: "arena", Data: arena(t, "a")}}, MaxPlayers: 4})
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(t.Context())
	go match.Run(ctx)
	var mu sync.Mutex
	var refusals []time.Time
	busy := false
	inner := server.Handler(match)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		if busy {
			refusals = append(refusals, time.Now())
			mu.Unlock()
			w.Header().Set("Retry-After", "1")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		mu.Unlock()
		inner.ServeHTTP(w, r)
	}))
	defer srv.Close()
	a.join("ws" + strings.TrimPrefix(srv.URL, "http") + "/ws")
	v.wait("game", func() bool { return a.game != nil })
	mu.Lock()
	busy = true
	mu.Unlock()
	stop()
	v.wait("attempts", func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(refusals) >= 3
	})
	a.lostAt = a.lostAt.Add(-rejoinTime)
	v.wait("end of attempts", func() bool { return a.link == nil })
	mu.Lock()
	defer mu.Unlock()
	for i := 1; i < len(refusals); i++ {
		if d := refusals[i].Sub(refusals[i-1]); d < 900*time.Millisecond {
			t.Errorf("attempt %d comes after %v", i+1, d)
		}
	}
	if !strings.Contains(a.notice, protocol.Busy) {
		t.Errorf("notice %q", a.notice)
	}
}

func TestPauseBeforeTheNextAttempt(t *testing.T) {
	lost := errors.New("lost")
	for attempt, want := range []time.Duration{0, 2 * time.Second, 4 * time.Second, 5 * time.Second, 5 * time.Second} {
		if got := rejoinPause(lost, attempt+1); got != want {
			t.Errorf("attempt %d waits for %v", attempt+1, got)
		}
	}
}

func TestLongBreakOfTheConnection(t *testing.T) {
	t.Parallel()
	match, err := server.NewMatch(server.Config{Maps: []server.MapFile{{Name: "arena", Data: arena(t, "a")}}, MaxPlayers: 4})
	if err != nil {
		t.Fatal(err)
	}
	go match.Run(t.Context())
	var broken atomic.Bool
	inner := server.Handler(match)
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if broken.Load() {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		inner.ServeHTTP(w, r)
	}))
	conns := &trackingListener{Listener: srv.Listener}
	srv.Listener = conns
	srv.Start()
	defer srv.Close()
	a := &app{assets: silent(), set: defaultSettings()}
	a.join("ws" + strings.TrimPrefix(srv.URL, "http") + "/ws")
	play := func(what string, most time.Duration, ok func() bool) {
		t.Helper()
		for start := time.Now(); !ok(); time.Sleep(10 * time.Millisecond) {
			if time.Since(start) > most || a.link == nil {
				t.Fatalf("no %s, notice %q", what, a.notice)
			}
			a.receive()
		}
	}
	play("game", 5*time.Second, func() bool { return a.game != nil })
	first, begin := a.game, time.Now()
	broken.Store(true)
	conns.dropAll()
	play("patience", 12*time.Second, func() bool { return time.Since(begin) > 10*time.Second })
	broken.Store(false)
	play("same server", 10*time.Second, func() bool { return a.game != nil && a.game != first })
	a.leave("")
}

func TestReasonsThatEndAttempts(t *testing.T) {
	for reason, want := range map[string]bool{
		protocol.LobbyClosed: true, protocol.Crowded: true, protocol.Busy: true, "lost": true,
		protocol.Idle: false, protocol.OtherPlace: false, protocol.WrongPassword: false, protocol.OldClient: false, protocol.OldServer: false,
		protocol.NobodyNew: false, protocol.RemovedByAdmin: false,
	} {
		if rejoinable(errors.New(reason)) != want {
			t.Errorf("%q: another attempt is not %v", reason, want)
		}
	}
}

func TestLastAttemptIsInTime(t *testing.T) {
	for _, err := range []error{errors.New("lost"), netclient.Busy{Wait: 30 * time.Second}} {
		if got := pauseBefore(err, 9, rejoinTime-2*time.Second); got > 2*time.Second {
			t.Errorf("%v: the last attempt waits for %v", err, got)
		}
		if got := pauseBefore(err, 3, 0); got != rejoinPause(err, 3) && got != rejoinTime {
			t.Errorf("%v: an early attempt waits for %v", err, got)
		}
	}
}

func TestBusyServerAtTheFirstAttempt(t *testing.T) {
	v := newVisitor(t)
	a := v.a
	match, err := server.NewMatch(server.Config{Maps: []server.MapFile{{Name: "arena", Data: arena(t, "a")}}, MaxPlayers: 4})
	if err != nil {
		t.Fatal(err)
	}
	go match.Run(t.Context())
	var refused atomic.Int32
	inner := server.Handler(match)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if refused.Add(1) <= 2 {
			w.Header().Set("Retry-After", "1")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		inner.ServeHTTP(w, r)
	}))
	defer srv.Close()
	a.join("ws" + strings.TrimPrefix(srv.URL, "http") + "/ws")
	v.wait("game", func() bool { return a.game != nil })
	a.leave("")
}
