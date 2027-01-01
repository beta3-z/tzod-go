package client

import (
	"testing"

	"github.com/hajimehoshi/ebiten/v2"
)

func TestWaterProgramsCompile(t *testing.T) {
	for _, program := range [][]byte{waterProgram, slopesProgram, aimProgram, reliefProgram, shineProgram} {
		if _, err := ebiten.NewShader(program); err != nil {
			t.Error(err)
		}
	}
}
