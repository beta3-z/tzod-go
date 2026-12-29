// Command tzod-server hosts a match.
package main

import (
	"context"
	"errors"
	"flag"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"tzod/internal/mapfile"
	"tzod/internal/script"
	"tzod/internal/server"
	"tzod/internal/sim"
)

var webDir string

func main() {
	addr := flag.String("addr", "localhost:8080", "address to listen on; use :8080 to accept players from the network")
	data := flag.String("data", "data", "directory with game data")
	maps := flag.String("maps", "dm1", "comma separated names of maps to play in turn")
	cfg := server.Config{Seed: rand.Uint32(), Log: slog.Default()}
	flag.IntVar(&cfg.MaxPlayers, "players", 16, "maximum number of players")
	flag.IntVar(&cfg.Bots, "bots", 0, "number of bots")
	difficulty := flag.Int("difficulty", int(sim.Medium), "difficulty of bots: 0 easy, 1 medium, 2 hard")
	flag.IntVar(&cfg.FragLimit, "frags", 20, "frag limit, 0 is no limit")
	flag.DurationVar(&cfg.TimeLimit, "time", 10*time.Minute, "time limit, 0 is no limit")
	flag.BoolVar(&cfg.Night, "night", false, "night mode")
	mod := flag.String("script", "", "Lua file to run at the start of every round")
	scenario := flag.String("scenario", "", "play a scenario, e.g. \"campaign/Battle City.lua\", instead of maps")
	flag.StringVar(&webDir, "web", "", "directory with the browser version, see tools/web.sh")
	flag.Parse()
	cfg.Password = os.Getenv("TZOD_PASSWORD") // arguments are seen by all users of the computer
	cfg.Difficulty = sim.Difficulty(*difficulty)

	err := addScripts(&cfg, *data, *mod, *scenario)
	if err == nil {
		err = run(*addr, *data, *maps, cfg)
	}
	if err != nil {
		slog.Error("server failed", "err", err)
		os.Exit(1)
	}
}

// addScripts makes the server run scripts of maps, a mod and a scenario.
func addScripts(cfg *server.Config, data, mod, scenario string) error {
	var code []byte
	if mod != "" {
		var err error
		if code, err = os.ReadFile(mod); err != nil {
			return err
		}
	}
	cfg.StartScripts = func(w *sim.World, m *mapfile.Map) (server.Scripts, error) {
		return script.StartMap(w, m, string(code), cfg.Log)
	}
	if scenario != "" {
		text, err := os.ReadFile(filepath.Join(data, scenario))
		if err != nil {
			return err
		}
		cfg.StartScenario = func() (server.Scenario, error) {
			return script.StartScenario(string(text), os.DirFS(data), rand.Uint32(), cfg.Log)
		}
	}
	return nil
}

func run(addr, data, maps string, cfg server.Config) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	for name := range strings.SplitSeq(maps, ",") {
		file, err := os.ReadFile(filepath.Join(data, "maps", name+".tzod"))
		if err != nil {
			return err
		}
		if _, err := mapfile.Pack(file); err != nil {
			slog.Warn("only players who have the map can join", "map", name, "err", err)
		}
		cfg.Maps = append(cfg.Maps, server.MapFile{Name: name, Data: file})
	}
	match, err := server.NewMatch(cfg)
	if err != nil {
		return err
	}
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		match.Run(ctx)
	}()

	mux := http.NewServeMux()
	mux.Handle("/", server.Handler(match))
	if webDir != "" {
		mux.Handle("GET /{$}", http.FileServer(http.Dir(webDir)))
		for _, file := range []string{"index.html", "tzod.wasm", "wasm_exec.js", "data.zip"} {
			mux.Handle("GET /"+file, http.FileServer(http.Dir(webDir)))
		}
	}
	srv := &http.Server{Addr: addr, Handler: mux, ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 16 << 10}
	context.AfterFunc(ctx, func() {
		<-ended // players are being disconnected
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		srv.Shutdown(ctx)
	})
	slog.Info("server started", "addr", addr, "maps", maps, "players", cfg.MaxPlayers, "bots", cfg.Bots, "password", cfg.Password != "")
	if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	<-ended
	return nil
}
