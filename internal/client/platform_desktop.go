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

const canHost = true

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

func userFiles() fs.FS {
	file, err := settingsPath()
	if err != nil {
		return nil
	}
	return os.DirFS(filepath.Dir(file))
}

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
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(data)
	if err := errors.Join(err, tmp.Sync(), tmp.Close()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), file)
}
