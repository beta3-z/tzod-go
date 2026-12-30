package server

import (
	"context"
	"io"
	"sync"

	"tzod/internal/protocol"
)

type LocalConn struct {
	c     *client
	leave func()
}

func (m *Match) Connect(ctx context.Context, hello protocol.Hello) (*LocalConn, error) {
	hello.Nick = cleanNick(hello.Nick)
	c := newClient(hello)
	if err := m.join(ctx, c); err != nil {
		return nil, err
	}
	return &LocalConn{c: c, leave: sync.OnceFunc(c.leave)}, nil
}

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

func (l *LocalConn) Send(m protocol.Message) { l.c.handle(m) }

func (l *LocalConn) Close() { l.leave() }
