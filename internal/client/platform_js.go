package client

import (
	"context"
	"errors"
	"io/fs"
	"syscall/js"

	"tzod/internal/server"
)

const canHost = false

func listen(context.Context, *server.Match, string) error {
	return errors.New("a browser cannot be a server")
}

const settingsKey = "tzod-go-settings"

func readSettings() ([]byte, error) {
	v := js.Global().Get("localStorage").Call("getItem", settingsKey)
	if v.IsNull() {
		return nil, nil
	}
	return []byte(v.String()), nil
}

func writeSettings(data []byte) error {
	js.Global().Get("localStorage").Call("setItem", settingsKey, string(data))
	return nil
}

// The editor needs files, so there is none in a browser yet.

func userFiles() fs.FS { return nil }

func writeMap(string, []byte) error { return errors.New("maps cannot be saved in a browser") }
