package client

import (
	"context"
	"errors"
	"net"
	"strings"
	"time"

	"github.com/coder/websocket"

	"tzod/internal/netclient"
	"tzod/internal/protocol"
	"tzod/internal/server"
)

// link is a connection to a server and, maybe, the server itself.
type link struct {
	in     chan protocol.Message // closed when the connection ends
	out    chan protocol.Message
	cancel context.CancelFunc
	match  *server.Match // nil when the server is remote
	err    error         // why in has been closed
}

// transport is a way to talk to a server.
type transport interface {
	Read(ctx context.Context) (protocol.Message, error)
	Send(ctx context.Context, m protocol.Message) error
	Close()
}

type remote struct {
	*netclient.Conn
	welcome protocol.Message // has come while joining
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

// normalizeAddress turns "host", "host:port" or a full address into a URL.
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

// connect joins a remote server in the background.
func connect(url, password string, hello protocol.Hello, lag time.Duration) *link {
	ctx, cancel := context.WithCancel(context.Background())
	return newLink(ctx, cancel, nil, lag, func(ctx context.Context) (transport, error) {
		conn, err := netclient.Dial(ctx, url, password, hello)
		if err != nil {
			return nil, err
		}
		return &remote{Conn: conn, welcome: conn.Welcome}, nil
	})
}

// host starts a match in this process and joins it. If addr is not empty, other
// players can join it too.
func host(cfg server.Config, addr string, hello protocol.Hello, lag time.Duration) (*link, error) {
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
	return newLink(ctx, cancel, match, lag, func(ctx context.Context) (transport, error) {
		conn, err := match.Connect(ctx, hello)
		if err != nil {
			return nil, err
		}
		return local{conn}, nil
	}), nil
}

func newLink(ctx context.Context, cancel context.CancelFunc, match *server.Match, lag time.Duration, dial func(context.Context) (transport, error)) *link {
	l := &link{in: make(chan protocol.Message, 256), out: make(chan protocol.Message, 64), cancel: cancel, match: match}
	go func() {
		defer close(l.in)
		defer cancel()
		l.err = l.run(ctx, lag, dial)
	}()
	return l
}

func (l *link) run(ctx context.Context, lag time.Duration, dial func(context.Context) (transport, error)) error {
	dialCtx, stop := context.WithTimeout(ctx, 7*time.Second)
	conn, err := dial(dialCtx)
	stop()
	if err != nil {
		return err
	}
	defer conn.Close()
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case m := <-l.out:
				if conn.Send(ctx, m) != nil {
					return // the reader will report the reason
				}
			}
		}
	}()

	// With an artificial lag messages wait here, keeping their order.
	type late struct {
		m  protocol.Message
		at time.Time
	}
	delayed := make(chan late, 1024)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for d := range delayed {
			time.Sleep(time.Until(d.at))
			select {
			case l.in <- d.m:
			case <-ctx.Done():
			}
		}
	}()
	defer func() { close(delayed); <-done }()

	for {
		m, err := conn.Read(ctx)
		if err != nil {
			if e, ok := errors.AsType[websocket.CloseError](err); ok {
				return errors.New(e.Reason)
			}
			return err
		}
		select {
		case delayed <- late{m, time.Now().Add(lag)}:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// send queues a message. If the network is stuck, it is better to lose some.
func (l *link) send(m protocol.Message) {
	select {
	case l.out <- m:
	default:
	}
}
