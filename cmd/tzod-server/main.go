package main

import (
	"cmp"
	"context"
	"errors"
	"flag"
	"log/slog"
	"math/rand/v2"
	"net"
	"net/http"
	"net/netip"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"tzod/internal/admin"
	"tzod/internal/mapfile"
	"tzod/internal/script"
	"tzod/internal/server"
	"tzod/internal/sim"
)

type options struct {
	addr, health, web string
	admin, state      string
	rooms, mostRooms  int
	access            server.Access
}

func main() {
	var opt options
	flag.StringVar(&opt.addr, "addr", "localhost:8080", "address to listen on; use :8080 to accept players from the network")
	flag.StringVar(&opt.health, "health", "", "internal address for /healthz, e.g. localhost:8081; do not open it to players")
	flag.Func("proxy", "comma separated addresses or networks of proxies whose X-Forwarded-For is believed", func(s string) (err error) {
		opt.access.Proxies, err = parseProxies(s)
		return err
	})
	opt.access.SeatsPerAddress = 64
	flag.Func("per-address", "maximum number of players from one address, 0 is no limit (default 64)", func(s string) (err error) {
		opt.access.SeatsPerAddress, err = parseSeats(s)
		return err
	})
	data := flag.String("data", "data", "directory with game data")
	maps := flag.String("maps", "", "comma separated names of maps to play in turn, with -rooms for quick games")
	flag.IntVar(&opt.rooms, "rooms", 0, "let players open so many rooms besides quick games, 0 is one game for everybody")
	flag.IntVar(&opt.mostRooms, "max-rooms", 50, "the largest number of rooms that can be set on the admin page")
	flag.StringVar(&opt.admin, "admin", "", "directory with the admin page, see tools/admin.sh; needs -rooms")
	flag.StringVar(&opt.state, "state", "state", "directory where the server keeps the secret path of the admin page and its settings")
	cfg := server.Config{Seed: rand.Uint32(), Log: slog.New(server.LimitLog(slog.Default().Handler()))}
	flag.IntVar(&cfg.MaxPlayers, "players", 16, "maximum number of players")
	flag.IntVar(&cfg.Bots, "bots", 0, "number of bots")
	difficulty := flag.Int("difficulty", int(sim.Medium), "difficulty of bots: 0 easy, 1 medium, 2 hard")
	flag.IntVar(&cfg.FragLimit, "frags", 20, "frag limit, 0 is no limit")
	flag.DurationVar(&cfg.TimeLimit, "time", 10*time.Minute, "time limit, 0 is no limit")
	flag.BoolVar(&cfg.Night, "night", false, "night mode")
	heavy := flag.Bool("heavy", true, "allow the heavy tank")
	flag.DurationVar(&cfg.IdleLimit, "idle", 0, "take players who do nothing for so long out of the match, e.g. 5m; 0 is never")
	mod := flag.String("script", "", "Lua file to run at the start of every round")
	scenario := flag.String("scenario", "", "play a scenario, e.g. \"campaign/Battle City.lua\", instead of maps")
	flag.StringVar(&opt.web, "web", "", "directory with the browser version, see tools/web.sh")
	flag.Parse()
	cfg.Password = os.Getenv("TZOD_PASSWORD")
	cfg.NoHeavy = !*heavy
	cfg.Difficulty = sim.Difficulty(*difficulty)

	if len(opt.access.Proxies) > 0 && cfg.IdleLimit == 0 {
		slog.Warn("players who do nothing keep their seats, set -idle for a public server")
	}

	err := addScripts(&cfg, *data, *mod, *scenario)
	if err == nil {
		err = run(opt, *data, *maps, cfg)
	}
	if err != nil {
		slog.Error("server failed", "err", err)
		os.Exit(1)
	}
}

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

func parseSeats(s string) (int, error) {
	n, err := strconv.Atoi(s)
	if err != nil {
		return 0, err
	}
	if n < 0 {
		return 0, errors.New("the number cannot be negative")
	}
	return cmp.Or(n, server.UnlimitedSeats), nil
}

func parseProxies(s string) ([]netip.Prefix, error) {
	var list []netip.Prefix
	for part := range strings.SplitSeq(s, ",") {
		part = strings.TrimSpace(part)
		prefix, err := netip.ParsePrefix(part)
		if err != nil {
			a, err := netip.ParseAddr(part)
			if err != nil {
				return nil, err
			}
			a = a.Unmap()
			prefix = netip.PrefixFrom(a, a.BitLen())
		}
		if a := prefix.Addr(); a.Is4In6() && prefix.Bits() >= 96 {
			prefix = netip.PrefixFrom(a.Unmap(), prefix.Bits()-96)
		}
		if prefix.Bits() == 0 {
			return nil, errors.New("everybody cannot be a proxy")
		}
		list = append(list, prefix)
	}
	return list, nil
}

func run(opt options, data, maps string, cfg server.Config) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if opt.rooms < 0 {
		return errors.New("-rooms cannot be negative")
	}
	var play game
	var store *admin.Store
	var err error
	actions := server.Unlimited(cfg.Log)
	opt.mostRooms = max(opt.mostRooms, opt.rooms)
	if opt.admin != "" {
		if store, err = openStore(opt, actions); err != nil {
			return err
		}
		if opt.rooms, err = store.Rooms(opt.rooms, opt.mostRooms); err != nil {
			slog.Warn("the saved number of rooms cannot be read", "err", err)
		}
	}
	if opt.rooms > 0 || store != nil {
		play, err = newRooms(opt, os.DirFS(data), maps, cfg)
	} else {
		play, err = newSingle(os.DirFS(data), maps, cfg)
	}
	if err != nil {
		return err
	}
	var failure error
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		failure = play.run(ctx)
		stop()
	}()

	entrance := server.NewEntrance(opt.access)
	mux := http.NewServeMux()
	mux.Handle("/", play.open(entrance))
	if opt.web != "" {
		files := entrance.Files(http.FileServer(http.Dir(opt.web)))
		mux.Handle("GET /{$}", files)
		for _, file := range []string{"index.html", "tzod.wasm", "wasm_exec.js", "data.zip"} {
			mux.Handle("GET /"+file, files)
		}
	}
	var pages http.Handler = mux
	if r, ok := play.(rooms); ok && store != nil {
		pages = withAdmin(opt, store, r.Lobby, entrance, actions, mux)
	}
	srv := server.NewHTTPServer(pages)
	srv.ErrorLog = slog.NewLogLogger(cfg.Log.Handler(), slog.LevelWarn)
	listener, err := net.Listen("tcp", opt.addr)
	if err != nil {
		return err
	}
	if opt.health != "" {
		internal, err := net.Listen("tcp", opt.health)
		if err != nil {
			return err
		}
		health := server.NewHTTPServer(server.Health(play.alive))
		go health.Serve(internal)
		defer health.Close()
	}
	context.AfterFunc(ctx, func() {
		<-ended
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		srv.Shutdown(ctx)
	})
	slog.Info("server started", "addr", opt.addr, "rooms", opt.rooms, "maps", maps, "players", cfg.MaxPlayers, "bots", cfg.Bots, "password", cfg.Password != "")
	if err := srv.Serve(entrance.Listener(listener)); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	<-ended
	return failure
}
