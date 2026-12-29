// Package netclient connects to a game server.
package netclient

import (
	"context"
	"errors"
	"fmt"

	"github.com/coder/websocket"

	"tzod/internal/protocol"
)

// maxMessage limits messages from the server. The largest is Welcome.
const maxMessage = 4 << 20

// Conn is a connection to a server. One goroutine may read while another writes.
type Conn struct {
	ws      *websocket.Conn
	Welcome *protocol.Welcome
}

// Dial joins the match at url, e.g. "ws://localhost:8080/ws".
func Dial(ctx context.Context, url string, hello protocol.Hello) (*Conn, error) {
	ws, _, err := websocket.Dial(ctx, url, nil)
	if err != nil {
		return nil, err
	}
	ws.SetReadLimit(maxMessage)
	c := &Conn{ws: ws}
	hello.Version = protocol.Version
	if err := c.send(ctx, &hello); err != nil {
		ws.CloseNow()
		return nil, err
	}
	m, err := c.Read(ctx)
	if err != nil {
		ws.CloseNow()
		if e, ok := errors.AsType[websocket.CloseError](err); ok {
			return nil, fmt.Errorf("server refused: %s", e.Reason)
		}
		return nil, err
	}
	w, ok := m.(*protocol.Welcome)
	if !ok {
		ws.CloseNow()
		return nil, fmt.Errorf("unexpected %T instead of welcome", m)
	}
	c.Welcome = w
	return c, nil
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
