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

func userDir() (string, error) {
	dir, err := os.UserConfigDir()
	return filepath.Join(dir, "tzod-go"), err
}

func readStored(name string) ([]byte, error) {
	dir, err := userDir()
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(filepath.Join(dir, name+".json"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	return data, err
}

func writeStored(name string, data []byte) error {
	dir, err := userDir()
	if err != nil {
		return err
	}
	return writeWhole(filepath.Join(dir, name+".json"), data)
}

func userFiles() fs.FS {
	dir, err := userDir()
	if err != nil {
		return nil
	}
	return os.DirFS(dir)
}

func writeMap(name string, data []byte) error {
	dir, err := userDir()
	if err != nil {
		return err
	}
	return writeWhole(filepath.Join(dir, filepath.FromSlash(mapPath(name))), data)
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
