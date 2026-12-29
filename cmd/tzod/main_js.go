// Command tzod in a browser. The page must be in one directory with data.zip.
package main

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"syscall/js"

	"tzod/internal/client"
)

func main() {
	if err := run(); err != nil {
		slog.Error("the game has failed", "err", err)
		js.Global().Get("document").Get("body").Set("textContent", "Ошибка: "+err.Error())
	}
}

func run() error {
	location := js.Global().Get("location")
	page, err := url.Parse(location.Get("href").String())
	if err != nil {
		return err
	}
	resp, err := http.Get(page.JoinPath("data.zip").String())
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("data.zip: %s", resp.Status)
	}
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	data, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		return err
	}
	scheme := "ws://"
	if page.Scheme == "https" {
		scheme = "wss://"
	}
	js.Global().Get("document").Call("getElementById", "loading").Call("remove")
	return client.Run(client.Options{Data: data, Bots: -1, Server: scheme + page.Host + "/ws"})
}
