package client

import (
	"context"
	"errors"
	"syscall/js"

	"tzod/internal/server"
)

const canHost = false

func listen(context.Context, *server.Match, string) error {
	return errors.New("браузер не может быть сервером")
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
