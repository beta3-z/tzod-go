package server

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"

	"tzod/internal/mapfile"
	"tzod/internal/netclient"
	"tzod/internal/protocol"
	"tzod/internal/script"
	"tzod/internal/sim"
)

type brokenAfter struct{ steps *int }

func (s brokenAfter) Step() {
	if *s.steps--; *s.steps < 0 {
		panic("a mistake in a match")
	}
}
func (brokenAfter) TakeMessages() []string { return nil }
func (brokenAfter) Close()                 { panic("a mistake at the end") }

func TestFailedMatchEndsAlone(t *testing.T) {
	t.Parallel()
	log := &bytes.Buffer{}
	steps := 30
	broken, err := NewMatch(Config{
		Maps: []MapFile{loadMap(t, "dm1")}, MaxPlayers: 4, Log: slog.New(slog.NewTextHandler(log, nil)),
		StartScripts: func(*sim.World, *mapfile.Map) (Scripts, error) { return brokenAfter{&steps}, nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	other := dial(t, start(t, 4), "other")
	result := make(chan error, 1)
	go func() { result <- broken.Run(t.Context()) }()
	ctx := testContext(t)
	c, err := broken.Connect(ctx, protocol.Hello{Nick: "a"})
	for err == nil {
		_, err = c.Read(ctx)
	}
	if !errors.Is(err, io.EOF) {
		t.Errorf("the player gets %v", err)
	}
	if err := <-result; err == nil {
		t.Error("the failure is not reported")
	}
	if !strings.Contains(log.String(), "a mistake in a match") || !strings.Contains(log.String(), "protection_test.go") {
		t.Errorf("no reason and place in the log: %s", log)
	}
	if _, err := broken.Connect(ctx, protocol.Hello{}); !errors.Is(err, errEnded) {
		t.Errorf("joined a failed match: %v", err)
	}
	waitFor(t, other, "another match", func(s *protocol.Snapshot) bool { return s.Tick > 60 })
}

type brokenAtEnd struct{}

func (brokenAtEnd) Step()                  {}
func (brokenAtEnd) TakeMessages() []string { return nil }
func (brokenAtEnd) Close()                 { panic("a mistake at the end") }

func TestFailureAtTheEndIsReported(t *testing.T) {
	m, err := NewMatch(Config{
		Maps: []MapFile{loadMap(t, "dm1")}, MaxPlayers: 4,
		StartScripts: func(*sim.World, *mapfile.Map) (Scripts, error) { return brokenAtEnd{}, nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(t.Context())
	stop()
	if err := m.Run(ctx); err == nil || !strings.Contains(err.Error(), "a mistake at the end") {
		t.Errorf("got %v", err)
	}
}

func TestFailureWhileJoining(t *testing.T) {
	t.Parallel()
	m, err := NewMatch(Config{Maps: []MapFile{loadMap(t, "dm1")}, MaxPlayers: 4})
	if err != nil {
		t.Fatal(err)
	}
	m.world = nil
	go m.Run(t.Context())
	if _, err := m.Connect(testContext(t), protocol.Hello{}); !errors.Is(err, errEnded) {
		t.Errorf("got %v", err)
	}
}

func TestStalledMatchKeepsNobodyWaiting(t *testing.T) {
	t.Parallel()
	m, err := NewMatch(Config{Maps: []MapFile{loadMap(t, "dm1")}, MaxPlayers: 4})
	if err != nil {
		t.Fatal(err)
	}
	e := NewEntrance(Access{SeatsPerAddress: 1})
	url := serveOn(t, e, e.Handler(m), func(*http.Server) {})
	began := time.Now()
	_, err = netclient.Dial(testContext(t), "ws://"+url+"/ws", "", protocol.Hello{Nick: "a"})
	if err == nil || !strings.Contains(err.Error(), errStalled.Error()) {
		t.Errorf("got %v", err)
	}
	if waited := time.Since(began); waited > 2*joinTimeout {
		t.Errorf("waited for %v", waited)
	}
	for ctx := testContext(t); ; time.Sleep(10 * time.Millisecond) {
		e.seats.mu.Lock()
		taken := e.seats.total
		e.seats.mu.Unlock()
		if taken == 0 {
			return
		}
		if ctx.Err() != nil {
			t.Fatalf("%d seats are still taken", taken)
		}
	}
}

func TestFailedConnectionLeaves(t *testing.T) {
	log := &bytes.Buffer{}
	c := newClient(protocol.Hello{})
	c.listen(slog.New(slog.NewTextHandler(log, nil)), func() (protocol.Message, error) { panic("a mistake in a reader") })
	select {
	case <-c.quit:
	default:
		t.Error("the player is still in the match")
	}
	if !strings.Contains(log.String(), "a mistake in a reader") {
		t.Errorf("log: %s", log)
	}
}

func healthOf(m *Match) int {
	w := httptest.NewRecorder()
	Health(m.Alive).ServeHTTP(w, httptest.NewRequest("GET", "/healthz", nil))
	return w.Code
}

func TestHealth(t *testing.T) {
	t.Parallel()
	hang, release := make(chan struct{}), make(chan struct{})
	m, err := NewMatch(Config{
		Maps: []MapFile{loadMap(t, "dm1")}, MaxPlayers: 4,
		StartScripts: func(*sim.World, *mapfile.Map) (Scripts, error) { return hanging{hang, release}, nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	expect := func(what string, want int) {
		t.Helper()
		ctx := testContext(t)
		for healthOf(m) != want {
			if ctx.Err() != nil {
				t.Fatalf("%s: got %d, want %d", what, healthOf(m), want)
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	if got := healthOf(m); got != http.StatusServiceUnavailable {
		t.Errorf("before the start: got %d", got)
	}
	ctx, stop := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { defer close(done); m.Run(ctx) }()
	expect("without players", http.StatusNoContent)
	m.SetPaused(true)
	time.Sleep(50 * time.Millisecond)
	expect("paused", http.StatusNoContent)
	m.SetPaused(false)
	if _, err := m.Connect(testContext(t), protocol.Hello{}); err != nil {
		t.Fatal(err)
	}
	<-hang
	expect("a tick that does not end", http.StatusServiceUnavailable)
	close(release)
	expect("after the hang", http.StatusNoContent)
	stop()
	<-done
	expect("after the end", http.StatusServiceUnavailable)

	w := httptest.NewRecorder()
	Handler(m).ServeHTTP(w, httptest.NewRequest("GET", "/healthz", nil))
	if w.Code != http.StatusNotFound {
		t.Errorf("health is open to players: %d", w.Code)
	}
}

type hanging struct{ hang, release chan struct{} }

func (s hanging) Step() {
	select {
	case s.hang <- struct{}{}:
		<-s.release
	case <-s.release:
	}
}
func (hanging) TakeMessages() []string { return nil }
func (hanging) Close()                 {}

var localProxy = []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8"), netip.MustParsePrefix("10.0.0.1/32")}

func TestAddressBehindProxy(t *testing.T) {
	const player, other = "192.0.2.1/32", "192.0.2.9/32"
	for _, x := range []struct {
		name, peer string
		header     []string
		proxies    []netip.Prefix
		want       string
		free       bool
	}{
		{"the player from the header", "127.0.0.1:5", []string{"192.0.2.1"}, localProxy, player, false},
		{"what the player wrote is ignored", "127.0.0.1:5", []string{"192.0.2.9, 192.0.2.1"}, localProxy, player, false},
		{"several headers", "127.0.0.1:5", []string{"192.0.2.9", "192.0.2.1"}, localProxy, player, false},
		{"several proxies", "127.0.0.1:5", []string{"192.0.2.9, 192.0.2.1, 10.0.0.1"}, localProxy, player, false},
		{"with a port", "127.0.0.1:5", []string{"192.0.2.1:77"}, localProxy, player, false},
		{"mapped", "[::ffff:127.0.0.1]:5", []string{"::ffff:192.0.2.1"}, localProxy, player, false},
		{"a network of IPv6", "127.0.0.1:5", []string{"2001:db8:1:2::5"}, localProxy, "2001:db8:1:2::/64", false},
		{"nonsense from the proxy", "127.0.0.1:5", []string{"192.0.2.9, unknown"}, localProxy, "127.0.0.1/32", false},
		{"no header", "127.0.0.1:5", nil, localProxy, "127.0.0.1/32", false},
		{"only proxies", "127.0.0.1:5", []string{"10.0.0.1"}, localProxy, "10.0.0.1/32", false},
		{"not a proxy", "192.0.2.9:5", []string{"192.0.2.1"}, localProxy, other, false},
		{"no proxies", "192.0.2.9:5", []string{"192.0.2.1"}, nil, other, false},
		{"this computer without proxies", "127.0.0.1:5", []string{"192.0.2.1"}, nil, "127.0.0.1/32", true},
	} {
		r := httptest.NewRequest("GET", "/ws", nil)
		r.RemoteAddr = x.peer
		for _, h := range x.header {
			r.Header.Add("X-Forwarded-For", h)
		}
		got := NewEntrance(Access{Proxies: x.proxies}).from(r)
		if got.prefix != netip.MustParsePrefix(x.want) || got.free != x.free {
			t.Errorf("%s: got %+v", x.name, got)
		}
	}
}

func startBehindProxy(t *testing.T, cfg Config, access Access) testServer {
	t.Helper()
	access.Proxies = localProxy
	return startEntrance(t, cfg, NewEntrance(access))
}

func openFrom(t *testing.T, s testServer, address string) (*websocket.Conn, int) {
	t.Helper()
	ws, answer, err := websocket.Dial(testContext(t), s.url, &websocket.DialOptions{HTTPHeader: http.Header{"X-Forwarded-For": {address}}})
	if err != nil {
		if answer == nil {
			t.Fatal(err)
		}
		return nil, answer.StatusCode
	}
	t.Cleanup(func() { ws.CloseNow() })
	return ws, answer.StatusCode
}

func joinFrom(t *testing.T, s testServer, address string) (*websocket.Conn, error) {
	t.Helper()
	ctx := testContext(t)
	ws, status := openFrom(t, s, address)
	if ws == nil {
		return nil, errors.New(http.StatusText(status))
	}
	ws.SetReadLimit(4 << 20)
	if _, _, err := ws.Read(ctx); err != nil {
		return nil, err
	}
	if err := ws.Write(ctx, websocket.MessageBinary, protocol.Encode(&protocol.Hello{Version: protocol.Version, Nick: "guest"})); err != nil {
		return nil, err
	}
	_, _, err := ws.Read(ctx)
	return ws, err
}

func TestSilentConnectionsDoNotCloseTheServerForOthers(t *testing.T) {
	t.Parallel()
	s := startBehindProxy(t, Config{Maps: []MapFile{loadMap(t, "dm1")}, MaxPlayers: 4}, Access{})
	for i := range maxWaitingPerAddress {
		if ws, status := openFrom(t, s, "192.0.2.1"); ws == nil {
			t.Fatalf("connection %d: %d", i+1, status)
		}
	}
	if _, status := openFrom(t, s, "192.0.2.1"); status != http.StatusServiceUnavailable {
		t.Errorf("one more connection of the same address: %d", status)
	}
	if _, err := joinFrom(t, s, "192.0.2.2"); err != nil {
		t.Errorf("another player cannot join: %v", err)
	}
}

func TestSeatsOfAnAddress(t *testing.T) {
	t.Parallel()
	s := startBehindProxy(t, Config{Maps: []MapFile{loadMap(t, "dm1")}, MaxPlayers: 16}, Access{SeatsPerAddress: 3})
	var first *websocket.Conn
	for i := range 3 {
		ws, err := joinFrom(t, s, "192.0.2.1")
		if err != nil {
			t.Fatalf("player %d: %v", i+1, err)
		}
		first = ws
	}
	_, err := joinFrom(t, s, "192.0.2.1")
	if e, ok := errors.AsType[websocket.CloseError](err); !ok || e.Reason != protocol.Crowded {
		t.Errorf("one more player of the same address: %v", err)
	}
	if _, err := joinFrom(t, s, "192.0.2.2"); err != nil {
		t.Errorf("a player of another address: %v", err)
	}
	first.CloseNow()
	for ctx := testContext(t); ; time.Sleep(200 * time.Millisecond) {
		if _, err := joinFrom(t, s, "192.0.2.1"); err == nil {
			return
		} else if ctx.Err() != nil {
			t.Fatalf("the seat is not free again: %v", err)
		}
	}
}

func TestSeatsOfAnAddressByDefault(t *testing.T) {
	from := placeOf(netip.MustParseAddr("192.0.2.1"))
	sit := func(a Access) (seats int) {
		for e := NewEntrance(a); seats < 1000; seats++ {
			if _, ok := e.seats.enter(from); !ok {
				break
			}
		}
		return seats
	}
	if got := sit(Access{}); got != usualSeatsPerAddress {
		t.Errorf("%d seats without a setting", got)
	}
	if got := sit(Access{SeatsPerAddress: UnlimitedSeats}); got != 1000 {
		t.Errorf("%d seats without a limit", got)
	}
}

func TestJoiningAgainAndAgain(t *testing.T) {
	t.Parallel()
	s := startBehindProxy(t, Config{Maps: []MapFile{loadMap(t, "dm1")}, MaxPlayers: 4}, Access{})
	joined, refused := 0, 0
	for range 3 * joinBurst {
		ws, status := openFrom(t, s, "192.0.2.1")
		if ws != nil {
			joined++
			ws.CloseNow()
		} else if status == http.StatusTooManyRequests {
			refused++
		} else {
			time.Sleep(time.Millisecond)
		}
	}
	if joined > joinBurst+5 || refused == 0 {
		t.Errorf("%d connections, %d refused", joined, refused)
	}
	if _, err := joinFrom(t, s, "192.0.2.2"); err != nil {
		t.Errorf("another player cannot join: %v", err)
	}
}

func TestMapsOfAnAddressAreLimited(t *testing.T) {
	m, err := NewMatch(Config{Maps: []MapFile{loadMap(t, "dm1")}, MaxPlayers: 100})
	if err != nil {
		t.Fatal(err)
	}
	budget := NewEntrance(Access{Proxies: localProxy}).maps
	place := placeOf(netip.MustParseAddr("192.0.2.1"))
	now := time.Unix(1000, 0)
	sent := func(c *client) (maps int) {
		for len(c.out) > 0 {
			if msg, err := protocol.Decode(<-c.out); err != nil {
				t.Fatal(err)
			} else if _, ok := msg.(*protocol.Map); ok {
				maps++
			}
		}
		return maps
	}
	var last *client
	total := 0
	for range mapBurst + 5 {
		c := newClient(protocol.Hello{})
		c.mayTakeMap = func() bool { return budget.allow(place, now) }
		if err := m.addClient(c); err != nil {
			t.Fatal(err)
		}
		c.askMap(m.hashes[0])
		m.step()
		total += sent(c)
		last = c
	}
	if total != mapBurst {
		t.Errorf("%d maps are sent, want %d", total, mapBurst)
	}
	now = now.Add(time.Minute)
	m.step()
	if sent(last) != 1 {
		t.Error("the map does not come later")
	}
}

func TestRatesForgetQuietAddresses(t *testing.T) {
	now := time.Unix(1000, 0)
	r := newRates(1, 5, 10)
	at := func(i int) place { return placeOf(netip.AddrFrom4([4]byte{192, 0, byte(i >> 8), byte(i)})) }
	for range 5 {
		r.allow(at(0), now)
	}
	for i := range 1000 {
		if !r.allow(at(i+1), now) {
			t.Fatalf("address %d is refused", i)
		}
	}
	if len(r.byAddress) > 10 {
		t.Errorf("%d addresses are kept", len(r.byAddress))
	}
	if r.allow(at(0), now) {
		t.Error("many other addresses clear the record of a busy one")
	}
	if !r.allow(at(0), now.Add(2*time.Second)) {
		t.Error("the address is refused for ever")
	}
}

func TestFloodOfTheLog(t *testing.T) {
	out := &bytes.Buffer{}
	h := newLimitedLog(slog.NewTextHandler(out, nil), time.Hour)
	log := slog.New(h).With("remote", "192.0.2.1")
	for range 10_000 {
		log.Info("player joined")
	}
	log.Error("the match failed")
	if got := strings.Count(out.String(), "player joined"); got < logBurst || got > logBurst+20 {
		t.Errorf("%d records of joins", got)
	}
	if !strings.Contains(out.String(), "the match failed") {
		t.Error("a flood hides other records")
	}
	h.state.report()
	if !strings.Contains(out.String(), "records are dropped") || !strings.Contains(out.String(), "count=99") {
		t.Errorf("dropped records are not counted: %s", out.String()[max(0, out.Len()-200):])
	}
	out.Reset()
	for i := range 10_000 {
		log.Info(strings.Repeat("x", i%1000))
	}
	if got := strings.Count(out.String(), "\n"); got > (maxLogMessages+1)*logBurst+100 {
		t.Errorf("%d records with different texts", got)
	}
	if len(h.state.byMessage) > maxLogMessages+1 {
		t.Errorf("%d texts are kept", len(h.state.byMessage))
	}
}

func TestUnlimitedLog(t *testing.T) {
	out := &bytes.Buffer{}
	limited := slog.New(LimitLog(slog.NewTextHandler(out, nil))).With("room", "7")
	for i := range 10_000 {
		limited.Info(strings.Repeat("x", i%1000))
	}
	out.Reset()
	audit := Unlimited(limited).With("by", "admin")
	for range 1000 {
		audit.Info("a player is banned")
	}
	if got := strings.Count(out.String(), `msg="a player is banned" room=7 by=admin`); got != 1000 {
		t.Errorf("%d of 1000 records are written", got)
	}
	usual := slog.New(slog.DiscardHandler)
	if Unlimited(usual) != usual {
		t.Error("a usual log is changed")
	}
}

func TestClassAndSkinAreChecked(t *testing.T) {
	long := strings.Repeat("Ж", 100)
	for _, x := range []struct {
		name        string
		noHeavy     bool
		class, skin string
		want, dress string
	}{
		{"usual", false, "heavy", "FBI Tank", "heavy", "FBI Tank"},
		{"heavy is forbidden", true, "heavy", "blue", "default", "blue"},
		{"unknown", false, "boss", "blue", "default", "blue"},
		{"long", false, long, long, "default", strings.Repeat("Ж", protocol.MaxNick)},
		{"garbage", false, "\xff\x00", "\x1b[2J\xff red\n", "default", "[2J red"},
		{"empty", false, "", "", "default", "red"},
	} {
		m, err := NewMatch(Config{Maps: []MapFile{loadMap(t, "dm1")}, MaxPlayers: 4, NoHeavy: x.noHeavy})
		if err != nil {
			t.Fatal(err)
		}
		if err := m.addClient(newClient(protocol.Hello{Class: x.class, Skin: x.skin})); err != nil {
			t.Fatal(err)
		}
		if p := m.world.Players()[0]; p.Class != x.want || p.Skin != x.dress {
			t.Errorf("%s: got %q, %q", x.name, p.Class, p.Skin)
		}
	}
}

func TestClassOfAScenarioIsKept(t *testing.T) {
	code := `loadmap("maps/dm1.tzod")
		classes.boss = {health = 800, percussion = 1, fragility = 1, width = 37, length = 37.5, mass = 1, inertia = 700,
			dry_fric = {450, 5000, 28}, vis_fric = {2, 2.5, 0}, power = {900, 40}, max_speed = {200, 3.4}}
		service("player_local", {nick="p", class="boss"})`
	m, err := NewMatch(Config{MaxPlayers: 4, NoHeavy: true, StartScenario: func() (Scenario, error) {
		return script.StartScenario(code, os.DirFS("../../data"), 1, slog.New(slog.DiscardHandler))
	}})
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		c := newClient(protocol.Hello{Class: "heavy"})
		if err := m.addClient(c); err != nil {
			t.Fatal(err)
		}
		if c.player == nil || c.player.Class != "boss" {
			t.Errorf("got %+v", c.player)
		}
	}
}

func TestIdlePlayersFreeTheirSeats(t *testing.T) {
	const limit = 2 * time.Second
	aim := func(tick int, in *sim.Control) { in.WeaponAngle, in.RotateWeapon = float32(tick)/100, tick%2 == 0 }
	drive := func(tick int, in *sim.Control) { in.Gas = float32(tick / 60 % 2) }
	hold := func(_ int, in *sim.Control) { in.Attack = true }
	still := func(int, *sim.Control) {}
	for _, x := range []struct {
		name  string
		limit time.Duration
		act   func(tick int, in *sim.Control)
		talks bool
		stays bool
	}{
		{"sends inputs and does nothing", limit, still, false, false},
		{"only aims", limit, aim, false, false},
		{"a stuck key", limit, hold, false, false},
		{"plays", limit, drive, false, true},
		{"talks", limit, still, true, true},
		{"without a limit", 0, still, false, true},
	} {
		m, err := NewMatch(Config{Maps: []MapFile{loadMap(t, "dm1")}, MaxPlayers: 4, IdleLimit: x.limit, TimeLimit: 3 * time.Second, Break: time.Second})
		if err != nil {
			t.Fatal(err)
		}
		c := newClient(protocol.Hello{})
		if err := m.addClient(c); err != nil {
			t.Fatal(err)
		}
		for tick := range 10 * sim.TickRate {
			var in sim.Control
			x.act(tick, &in)
			c.addInput(protocol.Input{Seq: uint32(tick + 1), Control: in})
			if x.talks && tick%60 == 0 {
				c.talk = bucket{rate: chatRate, burst: chatBurst}
				c.addChat("hi")
			}
			m.step()
			for len(c.out) > 0 {
				<-c.out
			}
		}
		if stays := len(m.clients) == 1; stays != x.stays {
			t.Errorf("%s: stays %v, want %v", x.name, stays, x.stays)
		}
		if want := map[bool]string{false: protocol.Idle}[x.stays]; c.reason() != want {
			t.Errorf("%s: the reason is %q", x.name, c.reason())
		}
	}
}

func TestIdlePlayerIsToldWhy(t *testing.T) {
	t.Parallel()
	s := startConfig(t, Config{Maps: []MapFile{loadMap(t, "dm1")}, MaxPlayers: 4, IdleLimit: time.Second})
	c := dial(t, s, "away")
	ctx := testContext(t)
	var err error
	for err == nil {
		_, err = c.Read(ctx)
	}
	if e, ok := errors.AsType[websocket.CloseError](err); !ok || e.Reason != protocol.Idle {
		t.Errorf("got %v", err)
	}
}

func TestFilesAtTheSameTimeAreLimited(t *testing.T) {
	var busy atomic.Int32
	release := make(chan struct{})
	h := NewEntrance(Access{Proxies: localProxy}).Files(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		busy.Add(1)
		<-release
	}))
	get := func(address string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", "/tzod.wasm", nil)
		r.RemoteAddr = "127.0.0.1:5"
		r.Header.Set("X-Forwarded-For", address)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	done := make(chan struct{})
	for range maxFilesPerAddress {
		go func() { get("192.0.2.1"); done <- struct{}{} }()
	}
	for busy.Load() < maxFilesPerAddress {
		time.Sleep(time.Millisecond)
	}
	if w := get("192.0.2.1"); w.Code != http.StatusServiceUnavailable || w.Header().Get("Retry-After") == "" {
		t.Errorf("one more file: %d", w.Code)
	}
	go func() { get("192.0.2.2"); done <- struct{}{} }()
	for busy.Load() < maxFilesPerAddress+1 {
		time.Sleep(time.Millisecond)
	}
	close(release)
	for range maxFilesPerAddress + 1 {
		<-done
	}
	if w := get("192.0.2.1"); w.Code != http.StatusOK {
		t.Errorf("after the others: %d", w.Code)
	}
}

func serveOn(t *testing.T, e *Entrance, h http.Handler, tune func(*http.Server)) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := NewHTTPServer(h)
	tune(srv)
	go srv.Serve(e.Listener(listener))
	t.Cleanup(func() { srv.Close() })
	return listener.Addr().String()
}

func TestSlowDownloads(t *testing.T) {
	t.Parallel()
	const part, parts = 64 << 10, 40
	for _, x := range []struct {
		name             string
		stalled, longest time.Duration
		pause            time.Duration
		reads, whole     bool
	}{
		{"slow but steady", 2 * time.Second, time.Minute, 20 * time.Millisecond, true, true},
		{"does not read", 300 * time.Millisecond, time.Minute, 0, false, false},
		{"slow for ever", 2 * time.Second, 300 * time.Millisecond, 50 * time.Millisecond, true, false},
	} {
		t.Run(x.name, func(t *testing.T) {
			t.Parallel()
			ended := make(chan error, 1)
			e := NewEntrance(Access{})
			e.stalled, e.longest = x.stalled, x.longest
			size := parts * part
			if !x.whole {
				size = 256 << 20
			}
			address := serveOn(t, e, e.Files(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Length", strconv.Itoa(size))
				var err error
				for sent := 0; err == nil && sent < size; sent += part {
					_, err = w.Write(make([]byte, part))
				}
				ended <- err
			})), func(s *http.Server) {
				if s.WriteTimeout <= 0 || s.ReadTimeout <= 0 || s.ReadHeaderTimeout <= 0 || s.IdleTimeout <= 0 {
					t.Errorf("no limits of time: %+v", s)
				}
				s.WriteTimeout = 100 * time.Millisecond
			})
			c, err := net.Dial("tcp", address)
			if err != nil {
				t.Fatal(err)
			}
			defer c.Close()
			io.WriteString(c, "GET / HTTP/1.1\r\nHost: a\r\nConnection: close\r\n\r\n")
			got := make(chan int64, 1)
			if x.reads {
				go func() {
					var n int64
					for err := error(nil); err == nil; time.Sleep(x.pause) {
						var more int64
						more, err = io.CopyN(io.Discard, c, part)
						n += more
					}
					got <- n
				}()
			}
			select {
			case err := <-ended:
				if (err == nil) != x.whole {
					t.Errorf("the download ends with %v", err)
				}
			case <-time.After(10 * time.Second):
				t.Fatal("the download does not end")
			}
			if x.whole {
				if n := <-got; n < int64(size) {
					t.Errorf("%d bytes of %d", n, size)
				}
			}
		})
	}
}

func TestGameOutlivesLimitsOfFiles(t *testing.T) {
	t.Parallel()
	m, err := NewMatch(Config{Maps: []MapFile{loadMap(t, "dm1")}, MaxPlayers: 4})
	if err != nil {
		t.Fatal(err)
	}
	go m.Run(t.Context())
	e := NewEntrance(Access{})
	address := serveOn(t, e, e.Handler(m), func(s *http.Server) { s.ReadTimeout, s.WriteTimeout = 300*time.Millisecond, 300*time.Millisecond })
	c := dial(t, testServer{url: "ws://" + address + "/ws"}, "a")
	begin := time.Now()
	for seq := uint32(1); time.Since(begin) < 1500*time.Millisecond; seq++ {
		if err := c.SendInput(testContext(t), protocol.Input{Seq: seq}); err != nil {
			t.Fatal(err)
		}
		waitFor(t, c, "snapshot", func(*protocol.Snapshot) bool { return true })
	}
}

type fakeConn struct {
	net.Conn
	from   net.Addr
	closed bool
}

func (c *fakeConn) RemoteAddr() net.Addr { return c.from }
func (c *fakeConn) Close() error         { c.closed = true; return nil }

type fakeListener struct {
	net.Listener
	waiting []*fakeConn
}

func (l *fakeListener) Accept() (net.Conn, error) {
	if len(l.waiting) == 0 {
		return nil, net.ErrClosed
	}
	c := l.waiting[0]
	l.waiting = l.waiting[1:]
	return c, nil
}

func TestOpenConnectionsAreLimited(t *testing.T) {
	accept := func(l net.Listener) (open []net.Conn) {
		for {
			c, err := l.Accept()
			if err != nil {
				return open
			}
			open = append(open, c)
		}
	}
	for _, x := range []struct {
		name, from string
		want       int
	}{
		{"one address", "192.0.2.1", maxConnectionsPerAddress},
		{"the proxy", "127.0.0.1", 3 * maxConnectionsPerAddress},
	} {
		inner := &fakeListener{}
		come := func(n int) {
			for range n {
				inner.waiting = append(inner.waiting, &fakeConn{from: &net.TCPAddr{IP: net.ParseIP(x.from), Port: 5}})
			}
		}
		l := NewEntrance(Access{Proxies: localProxy}).Listener(inner)
		come(3 * maxConnectionsPerAddress)
		all := inner.waiting
		open := accept(l)
		closed := 0
		for _, c := range all {
			if c.closed {
				closed++
			}
		}
		if len(open) != x.want || closed != len(all)-x.want {
			t.Errorf("%s: %d connections are open, %d closed", x.name, len(open), closed)
		}
		open[0].Close()
		open[0].Close()
		if come(2); x.want == maxConnectionsPerAddress && len(accept(l)) != 1 {
			t.Errorf("%s: the place is counted wrong after closing", x.name)
		}
	}
}

func TestBotsGiveWayToPeople(t *testing.T) {
	m, err := NewMatch(Config{Maps: []MapFile{loadMap(t, "dm1")}, MaxPlayers: 8, Fill: 3, FragLimit: 1, Break: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	count := func() (people, bots int) {
		nicks := map[string]bool{}
		for _, p := range m.world.Players() {
			if nicks[p.Nick] = true; p.IsBot() {
				bots++
			} else {
				people++
			}
		}
		if len(nicks) != people+bots {
			t.Errorf("the same names: %v", nicks)
		}
		return people, bots
	}
	var all []*client
	for i, want := range []int{2, 1, 0, 0} {
		c := newClient(protocol.Hello{Nick: strings.Repeat("p", i+1)})
		if err := m.addClient(c); err != nil {
			t.Fatal(err)
		}
		all = append(all, c)
		if people, bots := count(); people != i+1 || bots != want {
			t.Errorf("%d people, %d bots", people, bots)
		}
	}
	for i, want := range []int{0, 1, 2} {
		all[i].leave()
		m.step()
		if people, bots := count(); people != 3-i || bots != want {
			t.Errorf("after leaving: %d people, %d bots", people, bots)
		}
	}
	round := m.round
	m.endRound()
	for m.round == round {
		m.step()
		for len(all[3].out) > 0 {
			<-all[3].out
		}
	}
	if people, bots := count(); people != 1 || bots != 2 {
		t.Errorf("in the next round: %d people, %d bots", people, bots)
	}
}

func TestMatchOfOneRound(t *testing.T) {
	t.Parallel()
	m, err := NewMatch(Config{Maps: []MapFile{loadMap(t, "dm1")}, MaxPlayers: 2, OneRound: true, TimeLimit: time.Second, Break: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	ended := make(chan error, 1)
	go func() { ended <- m.Run(t.Context()) }()
	seat, err := m.Sit(testContext(t), protocol.Hello{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	rounds := 0
	for data := range seat.Out() {
		msg, err := protocol.Decode(data)
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := msg.(*protocol.RoundEnd); ok {
			rounds++
		}
	}
	if err := <-ended; err != nil || rounds != 1 || seat.Reason() != "" {
		t.Errorf("%d rounds, %v, %q", rounds, err, seat.Reason())
	}
}

func TestScoreAfterALostConnection(t *testing.T) {
	m, err := NewMatch(Config{Maps: []MapFile{loadMap(t, "dm1")}, MaxPlayers: 4})
	if err != nil {
		t.Fatal(err)
	}
	come := func(token byte) *client {
		c := newClient(protocol.Hello{Nick: "a", Token: [16]byte{token}})
		if err := m.addClient(c); err != nil {
			t.Fatal(err)
		}
		return c
	}
	leave := func(c *client) {
		c.player.Score, c.player.Deaths = 7, 3
		c.leave()
		m.dropClients()
	}
	check := func(what string, c *client, score, deaths int) {
		t.Helper()
		if c.player.Score != score || c.player.Deaths != deaths {
			t.Errorf("%s: score %d, deaths %d", what, c.player.Score, c.player.Deaths)
		}
	}
	leave(come(1))
	check("another player", come(2), 0, 0)
	back := come(1)
	check("the same player", back, 7, 3)
	leave(come(0))
	check("without a token", come(0), 0, 0)

	leave(back)
	kept := m.scores[[16]byte{1}]
	kept.left = kept.left.Add(-scoreKept)
	m.scores[[16]byte{1}] = kept
	m.cfg.MaxPlayers = 9
	check("too late", come(1), 0, 0)
	leave(come(3))
	if err := m.startRound(); err != nil {
		t.Fatal(err)
	}
	check("the next round", come(3), 0, 0)
}

func TestScoreAfterAQuickReturn(t *testing.T) {
	for name, leaves := range map[string]bool{"the old connection is closed": true, "the old connection is still open": false} {
		m, err := NewMatch(Config{Maps: []MapFile{loadMap(t, "dm1")}, MaxPlayers: 4})
		if err != nil {
			t.Fatal(err)
		}
		come := func() *client {
			c := newClient(protocol.Hello{Nick: "a", Token: [16]byte{1}})
			if err := m.addClient(c); err != nil {
				t.Fatal(err)
			}
			return c
		}
		old := come()
		old.player.Score, old.player.Deaths = 7, 3
		if leaves {
			old.leave()
		}
		back := come()
		if back.player.Score != 7 || back.player.Deaths != 3 {
			t.Errorf("%s: score %d, deaths %d", name, back.player.Score, back.player.Deaths)
		}
		back.player.Score = 9
		back.leave()
		m.dropClients()
		old.leave()
		m.dropClients()
		if last := come(); last.player.Score != 9 {
			t.Errorf("%s: the old score %d comes back", name, last.player.Score)
		}
	}
}

func TestCrowdFromOneAddress(t *testing.T) {
	t.Parallel()
	s := startBehindProxy(t, Config{Maps: []MapFile{loadMap(t, "dm1")}, MaxPlayers: 2 * usualSeatsPerAddress}, Access{})
	errs := make(chan error, usualSeatsPerAddress)
	for range usualSeatsPerAddress {
		go func() {
			_, err := joinFrom(t, s, "192.0.2.1")
			errs <- err
		}()
	}
	refused := 0
	for range usualSeatsPerAddress {
		if <-errs != nil {
			refused++
		}
	}
	if refused > 0 {
		t.Errorf("%d players are refused", refused)
	}
}
