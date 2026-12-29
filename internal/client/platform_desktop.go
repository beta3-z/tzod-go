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

// userFiles returns the directory for what the player makes.
func userFiles() fs.FS {
	file, err := settingsPath()
	if err != nil {
		return nil
	}
	return os.DirFS(filepath.Dir(file))
}

// writeMap saves a map of the player. The old file stays if anything fails.
func writeMap(name string, data []byte) error {
	file, err := settingsPath()
	if err != nil {
		return err
	}
	return writeWhole(filepath.Join(filepath.Dir(file), filepath.FromSlash(mapPath(name))), data)
}

func writeWhole(file string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(file), "*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name()) // does nothing after the renaming
	_, err = tmp.Write(data)
	if err := errors.Join(err, tmp.Sync(), tmp.Close()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), file)
}
