package server

import (
	"crypto/sha256"
	"errors"
	"math/rand/v2"
	"testing"
	"time"

	"github.com/coder/websocket"

	"tzod/internal/mapfile"
	"tzod/internal/netclient"
	"tzod/internal/protocol"
)

func TestPassword(t *testing.T) {
	t.Parallel()
	open := start(t, 4)
	locked := startConfig(t, Config{Maps: []MapFile{loadMap(t, "dm1")}, MaxPlayers: 4, Password: "тайна"})
	for _, x := range []struct {
		name     string
		server   testServer
		password string
		want     string
	}{
		{"no password is needed", open, "", ""},
		{"an extra password", open, "any", ""},
		{"right", locked, "тайна", ""},
		{"wrong", locked, "Тайна", protocol.WrongPassword},
		{"missing", locked, "", netclient.ErrLocked.Error()},
	} {
		begin := time.Now()
		c, err := netclient.Dial(testContext(t), x.server.url, x.password, protocol.Hello{Nick: "guest"})
		got := ""
		if err != nil {
			got = err.Error()
		} else {
			c.Close()
		}
		if got != x.want {
			t.Errorf("%s: got %q, want %q", x.name, got, x.want)
		}
		if x.want == protocol.WrongPassword && time.Since(begin) < guessDelay {
			t.Error("passwords can be guessed quickly")
		}
	}

	// A client that does not follow the rules.
	ctx := testContext(t)
	ws, _, err := websocket.Dial(ctx, locked.url, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.CloseNow()
	if err := ws.Write(ctx, websocket.MessageBinary, protocol.Encode(&protocol.Hello{Version: protocol.Version})); err != nil {
		t.Fatal(err)
	}
	for err == nil {
		var data []byte
		if _, data, err = ws.Read(ctx); err == nil {
			if m, _ := protocol.Decode(data); m != nil {
				if _, ok := m.(*protocol.Challenge); !ok {
					t.Fatalf("got %T without the password", m)
				}
			}
		}
	}
	if e, ok := errors.AsType[websocket.CloseError](err); !ok || e.Reason != protocol.WrongPassword {
		t.Errorf("got %v", err)
	}
}

func TestMapIsSentOnce(t *testing.T) {
	t.Parallel()
	file := loadMap(t, "dm1")
	s := startConfig(t, Config{Maps: []MapFile{file}, MaxPlayers: 4})
	c := dial(t, s, "guest")
	ctx := testContext(t)
	if err := c.AskMap(ctx, [32]byte{1}); err != nil { // there is no such map
		t.Fatal(err)
	}
	for range 50 {
		if err := c.AskMap(ctx, c.Welcome.MapHash); err != nil {
			t.Fatal(err)
		}
	}
	m := waitFor(t, c, "map", func(*protocol.Map) bool { return true })
	data, err := mapfile.Unpack(m.Packed)
	if err != nil || sha256.Sum256(data) != c.Welcome.MapHash {
		t.Fatalf("a wrong map, %v", err)
	}
	if m, err := c.Read(ctx); err != nil {
		t.Fatal(err)
	} else if _, ok := m.(*protocol.Welcome); !ok {
		t.Errorf("%T after the map", m)
	}
	snapshots, players := 0, 0
	for snapshots < 30 {
		m, err := c.Read(ctx)
		if err != nil {
			t.Fatal(err)
		}
		switch m.(type) {
		case *protocol.Map:
			t.Fatal("the map is sent again")
		case *protocol.Players:
			players++
		case *protocol.Snapshot:
			snapshots++
		}
	}
	if players == 0 {
		t.Error("the list of players is not sent again")
	}
}

// TestLargeMapIsNotSent uses a map that cannot be compressed.
func TestLargeMapIsNotSent(t *testing.T) {
	t.Parallel()
	noise := make([]byte, 60_000)
	rnd := rand.NewChaCha8([32]byte{})
	m := &mapfile.Map{Attrs: map[string]mapfile.Value{"width": mapfile.Int(10), "height": mapfile.Int(10)}}
	for range 12 {
		rnd.Read(noise)
		m.Objects = append(m.Objects, mapfile.NewObject("wood").With("note", mapfile.Text(string(noise))))
	}
	data, err := m.Encode()
	if err != nil {
		t.Fatal(err)
	}
	s := startConfig(t, Config{Maps: []MapFile{{Name: "noise", Data: data}}, MaxPlayers: 4})
	c := dial(t, s, "guest")
	if err := c.AskMap(testContext(t), c.Welcome.MapHash); err != nil {
		t.Fatal(err)
	}
	if m := waitFor(t, c, "answer", func(*protocol.Map) bool { return true }); len(m.Packed) != 0 {
		t.Errorf("%d bytes are sent", len(m.Packed))
	}
}
