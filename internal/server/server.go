package server

import (
	"cmp"
	"context"
	"crypto/rand"
	"errors"
	"log/slog"
	"runtime/debug"
	"time"

	"github.com/coder/websocket"

	"tzod/internal/protocol"
)

const (
	maxClientMessage = 1024
	maxChat          = 100
	helloTimeout     = 5 * time.Second
	idleTimeout      = 15 * time.Second
	writeTimeout     = 5 * time.Second
	guessDelay       = time.Second
	joinTimeout      = 5 * time.Second
)

type Visit func(ctx context.Context, hello protocol.Hello, line *Line) error

type Line struct {
	ws      *websocket.Conn
	visitor *visitor
	flow    bucket
}

func (l *Line) Read(ctx context.Context) (protocol.Message, error) {
	if wait := l.flow.delay(time.Now()); wait > 0 {
		time.Sleep(wait)
	}
	return read(ctx, l.ws, idleTimeout)
}

func (l *Line) Write(ctx context.Context, data []byte) error { return write(ctx, l.ws, data) }

func (l *Line) Ping(ctx context.Context) (time.Duration, error) {
	start := time.Now()
	err := l.ws.Ping(ctx)
	return time.Since(start), err
}

func (l *Line) MayTakeMap() bool { return l.visitor.mayTakeMap() }

func (l *Line) Address() string {
	if l.visitor.from.free {
		return ""
	}
	return l.visitor.from.prefix.String()
}

func greet(ctx context.Context, ws *websocket.Conn, key protocol.Key, log *slog.Logger) (*protocol.Hello, error) {
	challenge := &protocol.Challenge{Version: protocol.Version, Locked: key != nil}
	rand.Read(challenge.Nonce[:])
	if err := write(ctx, ws, protocol.Encode(challenge)); err != nil {
		return nil, err
	}
	msg, err := read(ctx, ws, helloTimeout)
	if err != nil {
		return nil, errors.New("hello expected")
	}
	hello, ok := msg.(*protocol.Hello)
	if !ok {
		return nil, errors.New("hello expected")
	}
	if hello.Version != protocol.Version {
		return nil, errors.New("client and server versions differ")
	}
	if key != nil && !key.Check(challenge.Nonce, hello.Proof) {
		log.Warn("wrong password")
		select {
		case <-time.After(guessDelay):
		case <-ctx.Done():
		}
		return nil, errors.New(protocol.WrongPassword)
	}
	return hello, nil
}

func (m *Match) visit(ctx context.Context, hello protocol.Hello, line *Line) error {
	c := newClient(hello)
	c.mayTakeMap = line.MayTakeMap
	joining, stop := context.WithTimeout(ctx, joinTimeout)
	err := m.join(joining, c)
	stop()
	if errors.Is(err, context.DeadlineExceeded) {
		return errStalled
	}
	if err != nil {
		return err
	}
	log := m.cfg.Log.With("remote", line.visitor.from.prefix.String())
	log.Info("player joined", "nick", c.hello.Nick)
	defer log.Info("player left", "nick", c.hello.Nick)

	readerDone := make(chan struct{})
	go func() {
		defer close(readerDone)
		c.listen(log, func() (protocol.Message, error) { return line.Read(ctx) })
	}()

	for data := range c.out {
		if err := line.Write(ctx, data); err != nil {
			c.leave()
			break
		}
	}
	line.Close(cmp.Or(c.reason(), "disconnected by the server"))
	<-readerDone
	return nil
}

func (l *Line) Close(reason string) {
	const goodbye = time.Second
	timer := time.AfterFunc(goodbye, func() { l.ws.CloseNow() })
	defer timer.Stop()
	l.ws.Close(websocket.StatusGoingAway, reason)
}

func (c *client) listen(log *slog.Logger, next func() (protocol.Message, error)) {
	defer c.leave()
	defer func() {
		if reason := recover(); reason != nil {
			log.Error("the connection failed", "err", reason, "stack", string(debug.Stack()))
		}
	}()
	for {
		msg, err := next()
		if err != nil || !c.handle(msg) {
			return
		}
	}
}

func (c *client) handle(msg protocol.Message) bool {
	switch msg := msg.(type) {
	case *protocol.Input:
		c.addInput(*msg)
	case *protocol.Chat:
		if text := protocol.CleanText(msg.Text, maxChat); text != "" {
			c.addChat(text)
		}
	case *protocol.MapRequest:
		c.askMap(msg.Hash)
	default:
		return false
	}
	return true
}

func read(ctx context.Context, ws *websocket.Conn, timeout time.Duration) (protocol.Message, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	_, data, err := ws.Read(ctx)
	if err != nil {
		return nil, err
	}
	return protocol.Decode(data)
}

func write(ctx context.Context, ws *websocket.Conn, data []byte) error {
	ctx, cancel := context.WithTimeout(ctx, writeTimeout)
	defer cancel()
	return ws.Write(ctx, websocket.MessageBinary, data)
}
