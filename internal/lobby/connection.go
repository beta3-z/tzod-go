package lobby

import (
	"context"
	"errors"
	"log/slog"
	"runtime/debug"
	"sync"
	"sync/atomic"
	"time"

	"tzod/internal/protocol"
)

const (
	sendQueue               = 64
	pingPause, pingTimeout  = 5 * time.Second, 10 * time.Second
	joinTimeout             = 5 * time.Second
	orderPause, orderFreely = 200 * time.Millisecond, 20
)

type Line interface {
	Read(ctx context.Context) (protocol.Message, error)
	Write(ctx context.Context, data []byte) error
	MayTakeMap() bool
	Address() string
	Ping(ctx context.Context) (time.Duration, error)
}

type target struct {
	match Match
	hello protocol.Hello
}

type connection struct {
	address string
	out     chan []byte
	moved   chan struct{}
	quit    chan struct{}
	ping    atomic.Int64

	mu   sync.Mutex
	why  string
	want *target
	seat Seat
}

func newConnection(address string) *connection {
	return &connection{address: address, out: make(chan []byte, sendQueue), moved: make(chan struct{}, 1), quit: make(chan struct{})}
}

func (c *connection) tell(m protocol.Message) { c.send(protocol.Encode(m)) }

func (c *connection) send(data []byte) {
	select {
	case c.out <- data:
	default:
		c.dismiss("")
	}
}

func (c *connection) dismiss(why string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	select {
	case <-c.quit:
	default:
		c.why = why
		close(c.quit)
	}
}

func (c *connection) reason() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.why
}

func (c *connection) place(m Match, hello protocol.Hello) {
	var want *target
	if m != nil {
		want = &target{m, hello}
	}
	c.mu.Lock()
	c.want = want
	seat := c.seat
	c.mu.Unlock()
	if seat != nil {
		seat.Leave()
	}
	select {
	case c.moved <- struct{}{}:
	default:
	}
}

func (c *connection) wanted() *target {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.want
}

func (c *connection) sit(s Seat, at *target) {
	c.mu.Lock()
	c.seat = s
	late := c.want != at
	c.mu.Unlock()
	if late {
		s.Leave()
	}
}

func (c *connection) stand() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.seat = nil
}

func (c *connection) giveUp(at *target) (wanted bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if wanted = c.want == at; wanted {
		c.want = nil
	}
	return wanted
}

func (c *connection) current() Seat {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.seat
}

func (l *Lobby) Serve(ctx context.Context, hello protocol.Hello, line Line) error {
	c := newConnection(line.Address())
	var g *guest
	var refusal error
	if err := l.do(func() { g, refusal = l.arrive(hello, c) }); err != nil {
		return err
	}
	if refusal != nil {
		return refusal
	}
	ctx, cancel := context.WithCancel(ctx)
	go c.measure(ctx, line)
	read := make(chan struct{})
	go func() {
		defer close(read)
		defer cancel()
		defer c.dismiss("")
		l.listen(ctx, g, c, line)
	}()
	err := l.talk(ctx, g, c, line)
	if s := c.current(); s != nil {
		s.Leave()
	}
	l.do(func() { l.lost(g, c) })
	if why := c.reason(); err == nil && why != "" {
		return errors.New(why)
	}
	cancel()
	<-read
	return nil
}

func (c *connection) measure(ctx context.Context, line Line) {
	ticker := time.NewTicker(pingPause)
	defer ticker.Stop()
	for {
		once, stop := context.WithTimeout(ctx, pingTimeout)
		ping, err := line.Ping(once)
		stop()
		if err == nil {
			c.ping.Store(int64(max(ping, 1)))
		}
		select {
		case <-ticker.C:
		case <-ctx.Done():
			return
		}
	}
}

func (l *Lobby) listen(ctx context.Context, g *guest, c *connection, line Line) {
	defer logPanic(l.cfg.Log)
	free := orderFreely
	last := time.Now()
	for {
		m, err := line.Read(ctx)
		if err != nil {
			return
		}
		switch m.(type) {
		case *protocol.Order, *protocol.Profile:
			free = min(orderFreely, free+int(time.Since(last)/orderPause))
			last = time.Now()
			if free--; free < 0 {
				free = 0
				time.Sleep(orderPause)
				last = time.Now()
			}
			if l.do(func() { l.take(g, c, m) }) != nil {
				return
			}
		case *protocol.Input, *protocol.MapRequest:
			if s := c.current(); s != nil {
				s.Handle(m)
			}
		case *protocol.Echo:
			c.tell(m)
		case *protocol.Chat:
		default:
			return
		}
	}
}

func logPanic(log *slog.Logger) {
	if reason := recover(); reason != nil {
		log.Error("the connection failed", "err", reason, "stack", string(debug.Stack()))
	}
}

func (l *Lobby) talk(ctx context.Context, g *guest, c *connection, line Line) error {
	defer logPanic(l.cfg.Log)
	var in *target
	var frames <-chan []byte
	for {
		select {
		case <-c.quit:
			return nil
		case data := <-c.out:
			if err := line.Write(ctx, data); err != nil {
				return err
			}
		case data, open := <-frames:
			if open {
				if err := line.Write(ctx, data); err != nil {
					return err
				}
				continue
			}
			why, left := c.current().Reason(), in
			c.stand()
			in, frames = nil, nil
			l.outside(g, c, left, why)
		case <-c.moved:
		}
		want := c.wanted()
		if want == in || in != nil {
			continue
		}
		for len(c.out) > 0 {
			if err := line.Write(ctx, <-c.out); err != nil {
				return err
			}
		}
		joining, stop := context.WithTimeout(ctx, joinTimeout)
		s, err := want.match.Join(joining, want.hello, line.MayTakeMap)
		stop()
		if err != nil {
			l.outside(g, c, want, "")
			continue
		}
		c.sit(s, want)
		in, frames = want, s.Out()
	}
}

func (l *Lobby) outside(g *guest, c *connection, left *target, why string) {
	if l.do(func() { l.stoodUp(g, c, left, why) }) != nil {
		c.dismiss(protocol.LobbyClosed)
	}
}
