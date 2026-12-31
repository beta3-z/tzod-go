package main

import (
	"cmp"
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"slices"
	"strings"
	"time"

	"tzod/internal/catalog"
	"tzod/internal/lobby"
	"tzod/internal/protocol"
	"tzod/internal/server"
	"tzod/internal/sim"
)

const (
	usualMap      = "dm1"
	usualRotation = "dm1,dm2,dm3,dm4,dm5"
	quickTanks    = 6
)

type game interface {
	run(ctx context.Context) error
	alive() bool
	open(e *server.Entrance) http.Handler
}

type single struct{ match *server.Match }

func (s single) run(ctx context.Context) error        { return s.match.Run(ctx) }
func (s single) alive() bool                          { return s.match.Alive() }
func (s single) open(e *server.Entrance) http.Handler { return e.Handler(s.match) }

func newSingle(files fs.FS, maps string, cfg server.Config) (game, error) {
	for name := range strings.SplitSeq(cmp.Or(maps, usualMap), ",") {
		m, err := catalog.Load(files, name)
		if err != nil {
			return nil, err
		}
		if err := m.Pack(); err != nil {
			slog.Warn("only players who have the map can join", "map", name, "err", err)
		}
		cfg.Maps = append(cfg.Maps, mapFile(m))
	}
	match, err := server.NewMatch(cfg)
	if err != nil {
		return nil, err
	}
	return single{match}, nil
}

func mapFile(m catalog.Map) server.MapFile {
	return server.MapFile{Name: m.Name, Data: m.Data, Ready: &server.ReadyMap{Parsed: m.Parsed, Packed: m.Packed, Hash: m.Hash}}
}

type rooms struct {
	*lobby.Lobby
	key protocol.Key
	log *slog.Logger
}

func (r rooms) run(ctx context.Context) error { return r.Run(ctx) }
func (r rooms) alive() bool                   { return r.Alive() }

func (r rooms) open(e *server.Entrance) http.Handler {
	return e.Open(r.key, r.log, func(ctx context.Context, hello protocol.Hello, line *server.Line) error {
		return r.Serve(ctx, hello, line)
	})
}

type match struct{ *server.Match }

func (m match) Join(ctx context.Context, hello protocol.Hello, mayTakeMap func() bool) (lobby.Seat, error) {
	seat, err := m.Sit(ctx, hello, mayTakeMap)
	if err != nil {
		return nil, err
	}
	return seat, nil
}

func newRooms(opt options, files fs.FS, rotation string, cfg server.Config) (game, error) {
	if cfg.StartScenario != nil {
		return nil, errors.New("a scenario cannot be played in rooms")
	}
	key, err := protocol.NewKey(cfg.Password)
	if err != nil {
		return nil, err
	}
	maps, refused, err := catalog.All(files)
	if err != nil {
		return nil, err
	}
	if refused != nil {
		slog.Warn("some maps are left out", "err", refused)
	}
	var names []string
	var ready []server.MapFile
	for _, m := range maps {
		names, ready = append(names, m.Name), append(ready, mapFile(m))
	}
	var quick []server.MapFile
	for name := range strings.SplitSeq(cmp.Or(rotation, usualRotation), ",") {
		i := slices.Index(names, name)
		if i < 0 {
			return nil, errors.New("no map " + name)
		}
		quick = append(quick, ready[i])
	}
	start := func(g lobby.Game) (lobby.Match, error) {
		m, err := server.NewMatch(roomConfig(g, cfg, ready, quick))
		if err != nil {
			return nil, err
		}
		return match{m}, nil
	}
	return rooms{key: key, log: cfg.Log, Lobby: lobby.New(lobby.Config{
		Maps: names, Start: start, Rooms: opt.rooms, PerAddress: max(0, opt.access.SeatsPerAddress), Log: cfg.Log,
	})}, nil
}

func roomConfig(g lobby.Game, usual server.Config, all, quick []server.MapFile) server.Config {
	s := g.Settings
	cfg := server.Config{
		MaxPlayers: 2 * int(s.Seats), Difficulty: sim.Difficulty(s.Difficulty), Seed: rand.Uint32(), Night: s.Night,
		FragLimit: int(s.Frags), TimeLimit: time.Duration(s.Minutes) * time.Minute, IdleLimit: usual.IdleLimit,
		NoHeavy: usual.NoHeavy || !s.Heavy, StartScripts: usual.StartScripts, Log: usual.Log,
	}
	if g.Quick {
		first := rand.IntN(len(quick))
		cfg.Maps = slices.Concat(quick[first:], quick[:first])
		cfg.Fill = quickTanks
		return cfg
	}
	cfg.Maps, cfg.OneRound = all[s.Map:s.Map+1], true
	cfg.Roster = server.UsualBots(int(s.Bots), cfg.Difficulty)
	for i := range cfg.Roster {
		if s.Teams > 0 {
			cfg.Roster[i].Team = i%int(s.Teams) + 1
		}
	}
	return cfg
}
