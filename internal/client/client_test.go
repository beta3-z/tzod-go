package client

import (
	"io/fs"
	"math"
	"math/rand/v2"
	"net"
	"net/http/httptest"
	"os"
	"path"
	"strings"
	"sync"
	"testing"
	"time"

	"tzod/internal/protocol"
	"tzod/internal/server"
	"tzod/internal/sim"
)

var testData = os.DirFS("../../data")

func silent() *assets {
	return &assets{data: testData, sounds: &soundBank{recent: map[string]int{}}}
}

func TestDecodeAllImages(t *testing.T) {
	count := 0
	err := fs.WalkDir(testData, "sprites", func(file string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || path.Ext(file) != ".tga" {
			return err
		}
		raw, err := fs.ReadFile(testData, file)
		if err != nil {
			return err
		}
		w, h, pixels, err := decodeTGA(raw)
		if err != nil || len(pixels) != w*h*4 {
			t.Errorf("%s: %dx%d, %d bytes, %v", file, w, h, len(pixels), err)
		}
		if _, _, _, err := decodeTGA(raw[:len(raw)/2]); err == nil {
			t.Errorf("%s: half of the file is accepted", file)
		}
		count++
		return nil
	})
	if err != nil || count < 130 {
		t.Errorf("%d images, %v", count, err)
	}
}

func TestFontEncoding(t *testing.T) {
	for r, want := range map[rune]int{'A': 65, 'А': 0xc0, 'я': 0xff, 'ё': 0xb8, '—': '-', '語': '?'} {
		if got := cp1251(r); got != want {
			t.Errorf("%c: got %#x, want %#x", r, got, want)
		}
	}
}

func TestAddress(t *testing.T) {
	for in, want := range map[string]string{
		" example.com ": "wss://example.com/ws", "example.com:99": "wss://example.com:99/ws", "example.com.": "wss://example.com./ws",
		"10.0.0.1:99": "ws://10.0.0.1:99/ws", "192.168.1.5": "ws://192.168.1.5:8080/ws", "100.64.1.1": "ws://100.64.1.1:8080/ws",
		"wss://a.b/ws": "wss://a.b/ws", "ws://a.b:1/ws": "ws://a.b:1/ws", "[::1]:5": "ws://[::1]:5/ws", "::1": "ws://[::1]:8080/ws",
		"localhost": "ws://localhost:8080/ws", "Laptop:81": "ws://Laptop:81/ws", "pc.local": "ws://pc.local:8080/ws",
		"8.8.8.8": "wss://8.8.8.8/ws", "2001:db8::1": "wss://[2001:db8::1]/ws", "[2001:db8::1]:5": "wss://[2001:db8::1]:5/ws",
		"https://a.b/play?x=1": "wss://a.b/ws", "http://a.b:5": "ws://a.b:5/ws",
	} {
		if got := normalizeAddress(in); got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
}

func playSession(t *testing.T, cfg server.Config, lag, duration time.Duration, tick func(g *game, c *sim.Control)) *game {
	t.Helper()
	for _, name := range []string{"dm2", "dm1"} {
		data, err := fs.ReadFile(testData, "maps/"+name+".tzod")
		if err != nil {
			t.Fatal(err)
		}
		cfg.Maps = append(cfg.Maps, server.MapFile{Name: name, Data: data})
	}
	cfg.MaxPlayers = 4
	l, err := host(cfg, "", protocol.Hello{Nick: "tester"}, Network{Lag: lag})
	if err != nil {
		t.Fatal(err)
	}
	defer l.cancel()
	a := &app{assets: silent(), link: l}
	ticker := time.NewTicker(time.Second / sim.TickRate)
	defer ticker.Stop()
	for start := time.Now(); time.Since(start) < duration; <-ticker.C {
		a.receive()
		if a.link == nil {
			t.Fatalf("the connection is lost: %s", a.notice)
		}
		if g := a.game; g != nil {
			var c sim.Control
			tick(g, &c)
			in := g.control(c)
			l.send(&in)
			g.step()
		}
	}
	return a.game
}

func TestMovementUnderLag(t *testing.T) {
	t.Parallel()
	rnd := rand.New(rand.NewPCG(1, 2))
	var c sim.Control
	var total, worst float32
	corrections, jumps, frames := 0, 0, 0
	var last sim.Vec2
	was := false
	playSession(t, server.Config{Seed: 3}, 150*time.Millisecond, 9*time.Second, func(g *game, out *sim.Control) {
		if frames%40 == 0 {
			c = sim.Control{Steering: sim.Direction(rnd.Float32() * 2 * math.Pi), Gas: 1}
		}
		*out = c
		if !g.alive {
			was = false
			return
		}
		frames++
		if slip := g.slip.Len(); slip > 0.5 {
			corrections++
			total += slip
			worst = max(worst, slip)
		}
		now := g.own.Pos.Add(g.slip)
		if was && now.Sub(last).Len() > 12 {
			jumps++
		}
		last, was = now, true
	})
	t.Logf("%d frames, corrected %d, average %.2f, worst %.1f, jumps %d", frames, corrections, total/float32(max(1, corrections)), worst, jumps)
	if frames < 200 {
		t.Fatal("the tank has not lived long enough")
	}
	if jumps > 0 || worst > 20 || corrections > frames/3 {
		t.Error("the movement is not smooth")
	}
}

func TestBattleSession(t *testing.T) {
	t.Parallel()
	seen := map[string]bool{}
	g := playSession(t, server.Config{Seed: 9, Bots: 6, Difficulty: sim.Hard, TimeLimit: 6 * time.Second, Break: time.Second}, 30*time.Millisecond, 10*time.Second, func(g *game, c *sim.Control) {
		seen[g.welcome.Map] = true
		if g.roundEnd > 0 {
			seen["end"] = true
		}
		if len(g.shots) > 0 {
			seen["shots"] = true
		}
		if len(g.effects.particles) > 0 {
			seen["particles"] = true
		}
		for id, s := range g.bodies {
			if s.Kind == sim.KindTank && g.tick-float64(g.shown.Tick) > 60 {
				t.Errorf("tank %d is out of date", id)
			}
		}
		if len(g.queue) > 60 {
			t.Fatalf("%d snapshots are waiting", len(g.queue))
		}
	})
	for _, what := range []string{"dm2", "dm1", "end", "shots", "particles"} {
		if !seen[what] {
			t.Errorf("have not seen %q", what)
		}
	}
	tanks := 0
	for _, s := range g.bodies {
		if s.Kind == sim.KindTank {
			tanks++
		}
	}
	if tanks != len(g.tanks) || tanks == 0 {
		t.Errorf("%d tanks, %d views", tanks, len(g.tanks))
	}
}

func TestSounds(t *testing.T) {
	t.Parallel()
	bank, err := loadSounds(testData)
	if err != nil {
		t.Fatal(err)
	}
	if len(bank.sounds) != 59 {
		t.Errorf("%d sounds", len(bank.sounds))
	}
	for name, s := range bank.sounds {
		if len(s) < 100 {
			t.Errorf("%s has only %d samples", name, len(s))
		}
	}
	if bank.sounds["pickup/ac_reload"] == nil {
		t.Error("no sound of the reload")
	}
	for _, name := range shootSounds {
		if bank.sounds[name] == nil {
			t.Errorf("no sound %q", name)
		}
	}
	bank.volume = 1
	left, right := bank.gain(sim.Vec2{X: 300}, 1)
	if left >= right || right <= 0 || right > 1 {
		t.Errorf("a sound on the right has volumes %v and %v", left, right)
	}
	v := &voice{bank: bank, samples: []int16{1000, 2000, 3000}, pitch: 0.5, left: 1, right: 0.5, loop: true}
	buf := make([]byte, 4*8)
	if n, err := v.Read(buf); n != len(buf) || err != nil {
		t.Errorf("read %d, %v", n, err)
	}
	if l, r := int16(uint16(buf[8])|uint16(buf[9])<<8), int16(uint16(buf[10])|uint16(buf[11])<<8); l != 2000 || r != 1000 {
		t.Errorf("the third sample is %d %d", l, r)
	}
	v.loop, v.done = false, true
	v.at = 3
	if n, err := v.Read(buf); n != 0 || err == nil {
		t.Errorf("a stopped sound gives %d bytes, %v", n, err)
	}
}

type trackingListener struct {
	net.Listener
	mu    sync.Mutex
	conns []net.Conn
}

func (l *trackingListener) Accept() (net.Conn, error) {
	c, err := l.Listener.Accept()
	l.mu.Lock()
	defer l.mu.Unlock()
	if err == nil {
		l.conns = append(l.conns, c)
	}
	return c, err
}

func (l *trackingListener) dropAll() {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, c := range l.conns {
		c.Close()
	}
}

func TestReconnect(t *testing.T) {
	t.Parallel()
	data, err := fs.ReadFile(testData, "maps/dm1.tzod")
	if err != nil {
		t.Fatal(err)
	}
	match, err := server.NewMatch(server.Config{Maps: []server.MapFile{{Name: "dm1", Data: data}}, MaxPlayers: 2})
	if err != nil {
		t.Fatal(err)
	}
	go match.Run(t.Context())
	srv := httptest.NewUnstartedServer(server.Handler(match))
	conns := &trackingListener{Listener: srv.Listener}
	srv.Listener = conns
	srv.Start()
	defer srv.Close()

	a := &app{assets: silent(), set: defaultSettings()}
	a.join("ws" + strings.TrimPrefix(srv.URL, "http") + "/ws")
	wait := func(what string, ok func() bool) {
		t.Helper()
		for deadline := time.Now().Add(5 * time.Second); !ok(); time.Sleep(10 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatalf("no %s, notice %q", what, a.notice)
			}
			a.receive()
		}
	}
	wait("game", func() bool { return a.game != nil })
	first := a.game
	conns.dropAll()
	wait("new game", func() bool { return a.game != nil && a.game != first })
	a.leave("")
}
