//go:build !js

package client

import (
	"context"
	"errors"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"tzod/internal/server"
)

// canHost tells that other players can join a game on this computer.
const canHost = true

// listen lets other players join the match.
func listen(ctx context.Context, match *server.Match, addr string) error {
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	srv := &http.Server{Handler: server.Handler(match), ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 16 << 10}
	go srv.Serve(listener)
	context.AfterFunc(ctx, func() { srv.Close() })
	return nil
}

func settingsPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "tzod-go", "settings.json"), nil
}

// readSettings returns nil if nothing has been saved yet.
func readSettings() ([]byte, error) {
	file, err := settingsPath()
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(file)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	return data, err
}

func writeSettings(data []byte) error {
	file, err := settingsPath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	return os.WriteFile(file, data, 0o644)
}
