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

const storedPrefix = "tzod-go-"

func readStored(name string) ([]byte, error) {
	v := js.Global().Get("localStorage").Call("getItem", storedPrefix+name)
	if v.IsNull() {
		return nil, nil
	}
	return []byte(v.String()), nil
}

func writeStored(name string, data []byte) error {
	js.Global().Get("localStorage").Call("setItem", storedPrefix+name, string(data))
	return nil
}

func userPath(string) string { return "" }

func userFiles() fs.FS { return nil }

func writeMap(string, []byte) error { return errors.New("maps cannot be saved in a browser") }
