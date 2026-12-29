package client

import (
	"crypto/sha256"
	"io/fs"
	"math"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/hajimehoshi/ebiten/v2"

	"tzod/internal/mapfile"
	"tzod/internal/protocol"
	"tzod/internal/server"
	"tzod/internal/sim"
)

// arena returns a map that the game does not have.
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

// TestUnknownMapsAreReceived plays two rounds on maps of the server. One of
// them has the name of a usual map.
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

// TestHostileMapAnswers checks what a bad server may answer.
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
	if data := must(readSettings()); strings.Contains(string(data), `"key"`) {
		t.Error("the password is saved")
	}
}

// TestHostileSnapshots sends wild numbers and draws what is accepted.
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
				send(&protocol.Snapshot{Events: []sim.Event{{Type: sim.EventType(kind), Kind: kind, ID: 1, Ref: 1, Pos: p, Dir: p, Value: x}}})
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

// TestUsualMapsArePossible makes sure that the checks do not stop honest games.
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
