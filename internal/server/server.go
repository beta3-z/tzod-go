// Package server runs matches and connects players to them.
package server

import (
	"cmp"
	"context"
	"crypto/rand"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"
	"unicode"

	"github.com/coder/websocket"

	"tzod/internal/protocol"
)

const (
	maxClientMessage = 1024
	maxNick          = 24 // characters
	maxChat          = 100
	helloTimeout     = 5 * time.Second
	idleTimeout      = 15 * time.Second
	writeTimeout     = 5 * time.Second
	guessDelay       = time.Second // after a wrong password
)

// Handler serves the game over WebSocket at /ws.
func Handler(m *Match) http.Handler {
	mux := http.NewServeMux()
	connections := newGate(m.cfg.MaxPlayers + spareConnections)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("GET /ws", func(w http.ResponseWriter, r *http.Request) {
		joined, leave, ok := connections.enter(r.RemoteAddr)
		if !ok {
			http.Error(w, "too many connections", http.StatusServiceUnavailable)
			return
		}
		defer leave()
		ws, err := websocket.Accept(w, r, nil)
		if err != nil {
			return // Accept has already replied
		}
		defer ws.CloseNow()
		ws.SetReadLimit(maxClientMessage)
		if err := serve(r.Context(), m, ws, joined, m.cfg.Log.With("remote", r.RemoteAddr)); err != nil {
			ws.Close(websocket.StatusPolicyViolation, err.Error())
		}
	})
	return mux
}

// serve handles one connection. The error is shown to the client.
func serve(ctx context.Context, m *Match, ws *websocket.Conn, joined func(), log *slog.Logger) error {
	challenge := &protocol.Challenge{Version: protocol.Version, Locked: m.key != nil}
	rand.Read(challenge.Nonce[:])
	if err := write(ctx, ws, protocol.Encode(challenge)); err != nil {
		return err
	}
	msg, err := read(ctx, ws, helloTimeout)
	if err != nil {
		return errors.New("hello expected")
	}
	hello, ok := msg.(*protocol.Hello)
	if !ok {
		return errors.New("hello expected")
	}
	if hello.Version != protocol.Version {
		return errors.New("client and server versions differ")
	}
	if m.key != nil && !m.key.Check(challenge.Nonce, hello.Proof) {
		log.Warn("wrong password")
		select { // the connection stays counted, so guessing is slow
		case <-time.After(guessDelay):
		case <-ctx.Done():
		}
		return errors.New(protocol.WrongPassword)
	}
	hello.Nick = cleanNick(hello.Nick)

	c := newClient(*hello)
	if err := m.join(ctx, c); err != nil {
		return err
	}
	joined()
	log.Info("player joined", "nick", hello.Nick)
	defer log.Info("player left", "nick", hello.Nick)

	readerDone := make(chan struct{})
	go func() {
		defer close(readerDone)
		defer c.leave()
		flow := bucket{rate: messageRate, burst: messageBurst}
		for {
			if wait := flow.delay(time.Now()); wait > 0 {
				time.Sleep(wait) // a flood is slowed down
			}
			msg, err := read(ctx, ws, idleTimeout)
			if err != nil {
				return
			}
			if !c.handle(msg) {
				return
			}
		}
	}()

	for data := range c.out {
		if err := write(ctx, ws, data); err != nil {
			c.leave()
			break
		}
	}
	// Say goodbye, but do not wait long for the answer.
	const goodbye = time.Second
	timer := time.AfterFunc(goodbye, func() { ws.CloseNow() })
	defer timer.Stop()
	ws.Close(websocket.StatusGoingAway, "disconnected by the server")
	<-readerDone
	return nil
}

// handle takes a message of a player. It returns false if the client must not
// send such messages.
func (c *client) handle(msg protocol.Message) bool {
	switch msg := msg.(type) {
	case *protocol.Input:
		c.addInput(*msg)
	case *protocol.Chat:
		if text := cleanText(msg.Text, maxChat); text != "" {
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

// cleanNick makes a nick safe to show in the game and in the log.
func cleanNick(s string) string { return cmp.Or(cleanText(s, maxNick), "Player") }

func cleanText(s string, limit int) string {
	s = strings.Map(func(r rune) rune {
		if !unicode.IsPrint(r) || r == unicode.ReplacementChar {
			return -1
		}
		return r
	}, s)
	runes := []rune(strings.TrimSpace(s))
	return string(runes[:min(len(runes), limit)])
}
