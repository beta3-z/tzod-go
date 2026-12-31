package main

import (
	"context"
	"fmt"
	"go/parser"
	"go/token"
	"log/slog"
	"net"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"tzod/internal/mapfile"
	"tzod/internal/netclient"
	"tzod/internal/protocol"
	"tzod/internal/server"
	"tzod/internal/sim"
)

type broken struct{}

func (broken) Step()                  { panic("a mistake") }
func (broken) TakeMessages() []string { return nil }
func (broken) Close()                 {}

func freeAddress(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().String()
}

func status(url string) int {
	r, err := http.Get(url)
	if err != nil {
		return 0
	}
	r.Body.Close()
	return r.StatusCode
}

func TestServerStopsAfterAFailure(t *testing.T) {
	opt := options{addr: freeAddress(t), health: freeAddress(t)}
	cfg := server.Config{MaxPlayers: 2, Log: slog.New(slog.DiscardHandler)}
	cfg.StartScripts = func(*sim.World, *mapfile.Map) (server.Scripts, error) { return broken{}, nil }
	ended := make(chan error, 1)
	go func() { ended <- run(opt, "../../data", "dm1", cfg) }()
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	for status("http://"+opt.health+"/healthz") != http.StatusNoContent {
		if ctx.Err() != nil {
			t.Fatal("the server does not start")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if got := status("http://" + opt.addr + "/healthz"); got != http.StatusNotFound {
		t.Errorf("health is open to players: %d", got)
	}
	if c, err := netclient.Dial(ctx, "ws://"+opt.addr+"/ws", "", protocol.Hello{}); err == nil {
		defer c.Close()
	}
	select {
	case err := <-ended:
		if err == nil || !strings.Contains(err.Error(), "a mistake") {
			t.Errorf("got %v", err)
		}
	case <-ctx.Done():
		t.Error("the server stays without a match")
	}
}

func TestModulesDoNotKnowEachOther(t *testing.T) {
	modules := []string{"server", "lobby", "catalog", "admin"}
	for _, m := range modules {
		files, err := filepath.Glob("../../internal/" + m + "/*.go")
		if err != nil || len(files) == 0 {
			t.Fatal(files, err)
		}
		for _, file := range files {
			if strings.HasSuffix(file, "_test.go") {
				continue
			}
			code, err := parser.ParseFile(token.NewFileSet(), file, nil, parser.ImportsOnly)
			if err != nil {
				t.Fatal(err)
			}
			for _, i := range code.Imports {
				if other := strings.TrimPrefix(strings.Trim(i.Path.Value, `"`), "tzod/internal/"); slices.Contains(modules, other) {
					t.Errorf("%s imports %s", file, other)
				}
			}
		}
	}
}

func TestParseProxies(t *testing.T) {
	for in, want := range map[string]string{
		"127.0.0.1":            "[127.0.0.1/32] <nil>",
		"127.0.0.1, ::1":       "[127.0.0.1/32 ::1/128] <nil>",
		"10.0.0.0/8,fd00::/64": "[10.0.0.0/8 fd00::/64] <nil>",
		"::ffff:127.0.0.1":     "[127.0.0.1/32] <nil>",
		"::ffff:10.0.0.0/104":  "[10.0.0.0/8] <nil>",
		"::ffff:0.0.0.0/96":    "[] everybody cannot be a proxy",
		"0.0.0.0/0":            "[] everybody cannot be a proxy",
	} {
		got, err := parseProxies(in)
		if s := fmt.Sprint(got, " ", err); s != want {
			t.Errorf("%s: got %s, want %s", in, s, want)
		}
	}
	for _, in := range []string{"", "proxy", "127.0.0.1,", "10.0.0.0/99"} {
		if got, err := parseProxies(in); err == nil {
			t.Errorf("%q is taken as %v", in, got)
		}
	}
}
