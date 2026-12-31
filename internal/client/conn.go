package client

import (
	"cmp"
	"context"
	"errors"
	"math/rand/v2"
	"net"
	"net/netip"
	"strings"
	"time"

	"github.com/coder/websocket"

	"tzod/internal/netclient"
	"tzod/internal/protocol"
	"tzod/internal/server"
)

type link struct {
	in     chan protocol.Message
	out    chan protocol.Message
	cancel context.CancelFunc
	match  *server.Match
	err    error
}

type transport interface {
	Read(ctx context.Context) (protocol.Message, error)
	Send(ctx context.Context, m protocol.Message) error
	Close()
}

type remote struct {
	*netclient.Conn
	first protocol.Message
}

func (r *remote) Read(ctx context.Context) (protocol.Message, error) {
	if m := r.first; m != nil {
		r.first = nil
		return m, nil
	}
	return r.Conn.Read(ctx)
}

func (r *remote) Close() { r.Conn.Close() }

type local struct{ *server.LocalConn }

func (l local) Send(_ context.Context, m protocol.Message) error {
	l.LocalConn.Send(m)
	return nil
}

func normalizeAddress(s string) string {
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "ws://") || strings.HasPrefix(s, "wss://") {
		return s
	}
	for page, scheme := range map[string]string{"https://": "wss://", "http://": "ws://"} {
		if rest, ok := strings.CutPrefix(s, page); ok {
			host, _, _ := strings.Cut(rest, "/")
			return scheme + host + "/ws"
		}
	}
	host, port, err := net.SplitHostPort(s)
	if err != nil {
		host, port = strings.Trim(s, "[]"), ""
	}
	if nearby(host) {
		return "ws://" + net.JoinHostPort(host, cmp.Or(port, "8080")) + "/ws"
	}
	if port != "" {
		return "wss://" + net.JoinHostPort(host, port) + "/ws"
	}
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	return "wss://" + host + "/ws"
}

var sharedNetwork = netip.MustParsePrefix("100.64.0.0/10")

func nearby(host string) bool {
	if a, err := netip.ParseAddr(host); err == nil {
		a = a.Unmap()
		return a.IsLoopback() || a.IsPrivate() || a.IsLinkLocalUnicast() || sharedNetwork.Contains(a)
	}
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	return !strings.Contains(host, ".") || strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".lan")
}

func connect(url, password string, hello protocol.Hello, network Network, pause time.Duration) *link {
	ctx, cancel := context.WithCancel(context.Background())
	return newLink(ctx, cancel, nil, network, pause, func(ctx context.Context) (transport, error) {
		conn, err := netclient.Dial(ctx, url, password, hello)
		if err != nil {
			return nil, err
		}
		return &remote{Conn: conn, first: conn.First}, nil
	})
}

func host(cfg server.Config, addr string, hello protocol.Hello, network Network) (*link, error) {
	match, err := server.NewMatch(cfg)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	if addr != "" {
		if err := listen(ctx, match, addr); err != nil {
			cancel()
			return nil, err
		}
	}
	go match.Run(ctx)
	return newLink(ctx, cancel, match, network, 0, func(ctx context.Context) (transport, error) {
		conn, err := match.Connect(ctx, hello)
		if err != nil {
			return nil, err
		}
		return local{conn}, nil
	}), nil
}

func newLink(ctx context.Context, cancel context.CancelFunc, match *server.Match, network Network, pause time.Duration, dial func(context.Context) (transport, error)) *link {
	l := &link{in: make(chan protocol.Message, 256), out: make(chan protocol.Message, 64), cancel: cancel, match: match}
	go func() {
		defer close(l.in)
		defer cancel()
		select {
		case <-time.After(pause):
			l.err = l.run(ctx, network, dial)
		case <-ctx.Done():
			l.err = ctx.Err()
		}
	}()
	return l
}

func (l *link) run(ctx context.Context, network Network, dial func(context.Context) (transport, error)) error {
	dialCtx, stop := context.WithTimeout(ctx, 7*time.Second)
	conn, err := dial(dialCtx)
	stop()
	if err != nil {
		return err
	}
	defer conn.Close()
	const mostWaiting = 1024
	inputs := make(chan late[protocol.Message], mostWaiting)
	go deliver(ctx, inputs, func(m protocol.Message) bool { return conn.Send(ctx, m) == nil })
	go func() {
		up := newRoad(network, inputsApart, rand.Uint64())
		for {
			select {
			case <-ctx.Done():
				return
			case m := <-l.out:
				select {
				case inputs <- late[protocol.Message]{m, up.arrival(time.Now())}:
				case <-ctx.Done():
					return
				}
			}
		}
	}()

	down := newRoad(network, snapshotsApart, rand.Uint64())
	received := make(chan late[protocol.Message], mostWaiting)
	done := make(chan struct{})
	go func() {
		defer close(done)
		deliver(ctx, received, func(m protocol.Message) bool {
			select {
			case l.in <- m:
				return true
			case <-ctx.Done():
				return false
			}
		})
	}()
	defer func() { close(received); <-done }()

	for {
		m, err := conn.Read(ctx)
		if err != nil {
			if e, ok := errors.AsType[websocket.CloseError](err); ok {
				return errors.New(e.Reason)
			}
			return err
		}
		select {
		case received <- late[protocol.Message]{m, down.arrival(time.Now())}:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

func rejoinPause(err error, attempt int) time.Duration {
	if busy, ok := errors.AsType[netclient.Busy](err); ok {
		return busy.Wait
	}
	return min(time.Duration(attempt-1)*2, 5) * time.Second
}

func (l *link) send(m protocol.Message) {
	select {
	case l.out <- m:
	default:
	}
}
