package client

import (
	"context"
	"errors"
	"math/rand/v2"
	"net"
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
	welcome protocol.Message
}

func (r *remote) Read(ctx context.Context) (protocol.Message, error) {
	if w := r.welcome; w != nil {
		r.welcome = nil
		return w, nil
	}
	return r.Conn.Read(ctx)
}

func (r *remote) Send(ctx context.Context, m protocol.Message) error {
	switch m := m.(type) {
	case *protocol.Input:
		return r.SendInput(ctx, *m)
	case *protocol.Chat:
		return r.SendChat(ctx, m.Text)
	case *protocol.MapRequest:
		return r.AskMap(ctx, m.Hash)
	}
	return nil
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
	if _, _, err := net.SplitHostPort(s); err != nil {
		s = net.JoinHostPort(strings.Trim(s, "[]"), "8080")
	}
	return "ws://" + s + "/ws"
}

func connect(url, password string, hello protocol.Hello, network Network, pause time.Duration) *link {
	ctx, cancel := context.WithCancel(context.Background())
	return newLink(ctx, cancel, nil, network, pause, func(ctx context.Context) (transport, error) {
		conn, err := netclient.Dial(ctx, url, password, hello)
		if err != nil {
			return nil, err
		}
		return &remote{Conn: conn, welcome: conn.Welcome}, nil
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
	return time.Duration(attempt-1) * 2 * time.Second
}

func (l *link) dismissed() bool { return l.err != nil && l.err.Error() == protocol.Idle }

func (l *link) send(m protocol.Message) {
	select {
	case l.out <- m:
	default:
	}
}
