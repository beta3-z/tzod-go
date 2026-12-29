package server

import (
	"context"
	"io"
	"sync"

	"tzod/internal/protocol"
)

// LocalConn is a connection of a player in the same process. It needs no
// network, so it also works in a browser.
type LocalConn struct {
	c     *client
	leave func()
}

// Connect joins a client from the same process.
func (m *Match) Connect(ctx context.Context, hello protocol.Hello) (*LocalConn, error) {
	hello.Nick = cleanNick(hello.Nick)
	c := newClient(hello)
	if err := m.join(ctx, c); err != nil {
		return nil, err
	}
	return &LocalConn{c: c, leave: sync.OnceFunc(c.leave)}, nil
}

// Read waits for the next message.
func (l *LocalConn) Read(ctx context.Context) (protocol.Message, error) {
	select {
	case data, ok := <-l.c.out:
		if !ok {
			return nil, io.EOF
		}
		return protocol.Decode(data)
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// Send handles a message of the client.
func (l *LocalConn) Send(m protocol.Message) { l.c.handle(m) }

// Close leaves the match.
func (l *LocalConn) Close() { l.leave() }
