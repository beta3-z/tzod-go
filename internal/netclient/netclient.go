package netclient

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/coder/websocket"

	"tzod/internal/protocol"
)

var ErrLocked = errors.New("the server needs a password")

const maxMessage = 4 << 20

type Busy struct{ Wait time.Duration }

func (Busy) Error() string { return protocol.Busy }

func waitOf(header string) time.Duration {
	const usual, most = 5, 30
	seconds, err := strconv.Atoi(header)
	if err != nil {
		seconds = usual
	}
	return time.Duration(min(max(seconds, 1), most)) * time.Second
}

type Conn struct {
	ws      *websocket.Conn
	First   protocol.Message
	Welcome *protocol.Welcome
}

func Dial(ctx context.Context, url, password string, hello protocol.Hello) (*Conn, error) {
	ws, answer, err := websocket.Dial(ctx, url, nil)
	if err != nil {
		if answer != nil && (answer.StatusCode == http.StatusTooManyRequests || answer.StatusCode == http.StatusServiceUnavailable) {
			return nil, Busy{waitOf(answer.Header.Get("Retry-After"))}
		}
		return nil, err
	}
	ws.SetReadLimit(maxMessage)
	c := &Conn{ws: ws}
	if err := c.join(ctx, password, hello); err != nil {
		ws.CloseNow()
		if e, ok := errors.AsType[websocket.CloseError](err); ok {
			if slices.Contains([]string{protocol.WrongPassword, protocol.Crowded, protocol.Busy, protocol.LobbyClosed}, e.Reason) {
				return nil, errors.New(e.Reason)
			}
			return nil, fmt.Errorf("server refused: %s", e.Reason)
		}
		return nil, err
	}
	return c, nil
}

func (c *Conn) join(ctx context.Context, password string, hello protocol.Hello) error {
	challenge, err := expect[*protocol.Challenge](ctx, c)
	if err != nil {
		return err
	}
	if challenge.Version > protocol.Version {
		return errors.New(protocol.OldClient)
	}
	if challenge.Version < protocol.Version {
		return errors.New(protocol.OldServer)
	}
	hello.Version = protocol.Version
	if challenge.Locked {
		key, err := protocol.NewKey(password)
		if err != nil {
			return err
		}
		if key == nil {
			return ErrLocked
		}
		hello.Proof = key.Proof(challenge.Nonce)
	}
	if err := c.Send(ctx, &hello); err != nil {
		return err
	}
	if c.First, err = c.Read(ctx); err != nil {
		return err
	}
	switch m := c.First.(type) {
	case *protocol.Welcome:
		c.Welcome = m
	case *protocol.Session:
	default:
		return fmt.Errorf("unexpected %T", m)
	}
	return nil
}

func expect[T protocol.Message](ctx context.Context, c *Conn) (T, error) {
	var want T
	m, err := c.Read(ctx)
	if err != nil {
		return want, err
	}
	got, ok := m.(T)
	if !ok {
		return want, fmt.Errorf("unexpected %T instead of %T", m, want)
	}
	return got, nil
}

func (c *Conn) Send(ctx context.Context, m protocol.Message) error {
	return c.ws.Write(ctx, websocket.MessageBinary, protocol.Encode(m))
}

func (c *Conn) SendInput(ctx context.Context, in protocol.Input) error { return c.Send(ctx, &in) }

func (c *Conn) SendChat(ctx context.Context, text string) error {
	return c.Send(ctx, &protocol.Chat{Text: text})
}

func (c *Conn) AskMap(ctx context.Context, hash [32]byte) error {
	return c.Send(ctx, &protocol.MapRequest{Hash: hash})
}

func (c *Conn) Read(ctx context.Context) (protocol.Message, error) {
	_, data, err := c.ws.Read(ctx)
	if err != nil {
		return nil, err
	}
	return protocol.Decode(data)
}

func (c *Conn) Close() error { return c.ws.Close(websocket.StatusNormalClosure, "") }
