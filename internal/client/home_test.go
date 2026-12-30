package client

import (
	"errors"
	"os"
	"testing"
)

func TestMain(m *testing.M) {
	home := must(os.MkdirTemp("", "tzod-go-test-*"))
	if err := errors.Join(os.Setenv("HOME", home), os.Setenv("XDG_CONFIG_HOME", home), os.Setenv("AppData", home)); err != nil {
		panic(err)
	}
	code := m.Run()
	os.RemoveAll(home)
	os.Exit(code)
}
