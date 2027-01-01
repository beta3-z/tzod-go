package client

import (
	"testing"

	"github.com/hajimehoshi/ebiten/v2"
)

func TestWaterProgramCompiles(t *testing.T) {
	if _, err := ebiten.NewShader(waterProgram); err != nil {
		t.Error(err)
	}
}
