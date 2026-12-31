package server

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/coder/websocket"

	"tzod/internal/protocol"
)

const (
	maxWaiting, maxWaitingPerAddress         = 1024, 64
	maxFiles, maxFilesPerAddress             = 128, 16
	maxConnections, maxConnectionsPerAddress = 2048, 256

	joinRate, joinBurst = 2, 96
	mapRate, mapBurst   = 0.1, 10
	maxAddresses        = 4096

	usualSeatsPerAddress = 64
	UnlimitedSeats       = -1

	stalledDownload = 30 * time.Second
	longestDownload = 30 * time.Minute
)

type Access struct {
	Proxies         []netip.Prefix
	SeatsPerAddress int
}

type Entrance struct {
	proxies                            []netip.Prefix
	waiting, seats, files, connections *gate
	joins, maps                        *rates
	stalled, longest                   time.Duration
}

func NewEntrance(a Access) *Entrance {
	return &Entrance{
		proxies:     a.Proxies,
		waiting:     newGate(maxWaiting, maxWaitingPerAddress),
		seats:       newGate(0, cmp.Or(a.SeatsPerAddress, usualSeatsPerAddress)),
		files:       newGate(maxFiles, maxFilesPerAddress),
		connections: newGate(maxConnections, maxConnectionsPerAddress),
		joins:       newRates(joinRate, joinBurst, maxAddresses),
		maps:        newRates(mapRate, mapBurst, maxAddresses),
		stalled:     stalledDownload,
		longest:     longestDownload,
	}
}

func Handler(m *Match) http.Handler { return NewEntrance(Access{}).Handler(m) }

func Health(alive func() bool) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		if !alive() {
			http.Error(w, "the game does not run", http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	return mux
}

func NewHTTPServer(h http.Handler) *http.Server {
	return &http.Server{
		Handler: h, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 30 * time.Second,
		IdleTimeout: 30 * time.Second, MaxHeaderBytes: 16 << 10,
	}
}

func (e *Entrance) Handler(m *Match) http.Handler { return e.Open(m.key, m.cfg.Log, m.visit) }

func (e *Entrance) Open(key protocol.Key, log *slog.Logger, visit Visit) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /ws", func(w http.ResponseWriter, r *http.Request) {
		from := e.from(r)
		log := log.With("remote", from.prefix.String())
		if !e.joins.allow(from, time.Now()) {
			log.Warn("connections come too often")
			refuse(w, http.StatusTooManyRequests)
			return
		}
		leave, ok := e.waiting.enter(from)
		if !ok {
			log.Warn("too many connections")
			refuse(w, http.StatusServiceUnavailable)
			return
		}
		v := &visitor{entrance: e, from: from, leaveWaiting: leave}
		defer v.leave()
		ws, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer ws.CloseNow()
		ws.SetReadLimit(maxClientMessage)
		if err := v.serve(r.Context(), ws, key, log, visit); err != nil {
			ws.Close(websocket.StatusPolicyViolation, err.Error())
		}
	})
	return mux
}

func (e *Entrance) Files(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		leave, ok := e.files.enter(e.from(r))
		if !ok {
			refuse(w, http.StatusServiceUnavailable)
			return
		}
		defer leave()
		h.ServeHTTP(&downloadWriter{w, e.stalled, time.Now().Add(e.longest)}, r)
	})
}

type downloadWriter struct {
	http.ResponseWriter
	stalled time.Duration
	end     time.Time
}

func (w *downloadWriter) Write(data []byte) (int, error) {
	deadline := time.Now().Add(w.stalled)
	if deadline.After(w.end) {
		deadline = w.end
	}
	http.NewResponseController(w.ResponseWriter).SetWriteDeadline(deadline)
	return w.ResponseWriter.Write(data)
}

func refuse(w http.ResponseWriter, status int) {
	w.Header().Set("Retry-After", "5")
	http.Error(w, "too many connections", status)
}

type visitor struct {
	entrance     *Entrance
	from         place
	leaveWaiting func()
	leaveSeat    func()
}

func (v *visitor) serve(ctx context.Context, ws *websocket.Conn, key protocol.Key, log *slog.Logger, visit Visit) error {
	hello, err := greet(ctx, ws, key, log)
	if err != nil {
		return err
	}
	if !v.sit() {
		return errors.New(protocol.Crowded)
	}
	return visit(ctx, *hello, &Line{ws: ws, visitor: v, flow: bucket{rate: messageRate, burst: messageBurst}})
}

func (v *visitor) sit() bool {
	leave, ok := v.entrance.seats.enter(v.from)
	if ok {
		v.leaveSeat = leave
		v.leaveWaiting()
	}
	return ok
}

func (v *visitor) leave() {
	v.leaveWaiting()
	if v.leaveSeat != nil {
		v.leaveSeat()
	}
}

func (v *visitor) mayTakeMap() bool { return v.entrance.maps.allow(v.from, time.Now()) }

func (e *Entrance) Address(r *http.Request) string { return e.from(r).prefix.String() }

func (e *Entrance) from(r *http.Request) place {
	peer := addressOf(r.RemoteAddr)
	if !e.trusts(peer) {
		return e.place(peer)
	}
	from := peer
	hops := strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",")
	for _, hop := range slices.Backward(hops) {
		a := addressOf(strings.TrimSpace(hop))
		if !a.IsValid() {
			break
		}
		if from = a; !e.trusts(a) {
			break
		}
	}
	return e.place(from)
}

func (e *Entrance) place(a netip.Addr) place {
	p := placeOf(a)
	p.free = len(e.proxies) == 0 && a.IsLoopback()
	return p
}

func (e *Entrance) trusts(a netip.Addr) bool {
	return slices.ContainsFunc(e.proxies, func(p netip.Prefix) bool { return p.Contains(a) })
}

func addressOf(s string) netip.Addr {
	a, err := netip.ParseAddr(s)
	if err != nil {
		ap, _ := netip.ParseAddrPort(s)
		a = ap.Addr()
	}
	return a.Unmap().WithZone("")
}

type limitedListener struct {
	net.Listener
	entrance *Entrance
}

type countedConn struct {
	net.Conn
	leave func()
}

func (e *Entrance) Listener(l net.Listener) net.Listener { return limitedListener{l, e} }

func (l limitedListener) Accept() (net.Conn, error) {
	for {
		c, err := l.Listener.Accept()
		if err != nil {
			return nil, err
		}
		peer := addressOf(c.RemoteAddr().String())
		from := l.entrance.place(peer)
		from.free = from.free || l.entrance.trusts(peer)
		if leave, ok := l.entrance.connections.enter(from); ok {
			return countedConn{c, leave}, nil
		}
		c.Close()
	}
}

func (c countedConn) Close() error {
	defer c.leave()
	return c.Conn.Close()
}
