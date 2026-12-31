package server

import (
	"context"

	"tzod/internal/protocol"
)

type Seat struct{ c *client }

func (m *Match) Sit(ctx context.Context, hello protocol.Hello, mayTakeMap func() bool) (*Seat, error) {
	c := newClient(hello)
	c.mayTakeMap = mayTakeMap
	if err := m.join(ctx, c); err != nil {
		return nil, err
	}
	return &Seat{c}, nil
}

func (s *Seat) Out() <-chan []byte { return s.c.out }

func (s *Seat) Handle(m protocol.Message) bool { return s.c.handle(m) }

func (s *Seat) Leave() { s.c.leave() }

func (s *Seat) Reason() string { return s.c.reason() }
