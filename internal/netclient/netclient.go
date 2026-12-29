// Package netclient connects to a game server.
package netclient

import (
	"context"
	"errors"
	"fmt"

	"github.com/coder/websocket"

	"tzod/internal/protocol"
)

// ErrLocked tells that the server needs a password, and there is none.
var ErrLocked = errors.New("the server needs a password")

// maxMessage limits messages from the server. The largest is Welcome.
const maxMessage = 4 << 20

// Conn is a connection to a server. One goroutine may read while another writes.
type Conn struct {
	ws      *websocket.Conn
	Welcome *protocol.Welcome
}

// Dial joins the match at url, e.g. "ws://localhost:8080/ws". The password is
// used only if the server asks for it.
func Dial(ctx context.Context, url, password string, hello protocol.Hello) (*Conn, error) {
	ws, _, err := websocket.Dial(ctx, url, nil)
	if err != nil {
		return nil, err
	}
	ws.SetReadLimit(maxMessage)
	c := &Conn{ws: ws}
	if err := c.join(ctx, password, hello); err != nil {
		ws.CloseNow()
		if e, ok := errors.AsType[websocket.CloseError](err); ok {
			if e.Reason == protocol.WrongPassword {
				return nil, errors.New(protocol.WrongPassword)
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
	if challenge.Version != protocol.Version {
		return errors.New("client and server versions differ")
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
	if err := c.send(ctx, &hello); err != nil {
		return err
	}
	c.Welcome, err = expect[*protocol.Welcome](ctx, c)
	return err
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

func (c *Conn) send(ctx context.Context, m protocol.Message) error {
	return c.ws.Write(ctx, websocket.MessageBinary, protocol.Encode(m))
}

// SendInput sends what the player does.
func (c *Conn) SendInput(ctx context.Context, in protocol.Input) error { return c.send(ctx, &in) }

// SendChat sends a text to all players.
func (c *Conn) SendChat(ctx context.Context, text string) error {
	return c.send(ctx, &protocol.Chat{Text: text})
}

// AskMap asks for the map of the round.
func (c *Conn) AskMap(ctx context.Context, hash [32]byte) error {
	return c.send(ctx, &protocol.MapRequest{Hash: hash})
}

// Read waits for the next message.
func (c *Conn) Read(ctx context.Context) (protocol.Message, error) {
	_, data, err := c.ws.Read(ctx)
	if err != nil {
		return nil, err
	}
	return protocol.Decode(data)
}

// Close leaves the match.
func (c *Conn) Close() error { return c.ws.Close(websocket.StatusNormalClosure, "") }
