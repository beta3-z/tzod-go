package client

import (
	"image"
	"testing"

	"github.com/hajimehoshi/ebiten/v2"

	"tzod/internal/sim"
)

func TestThemesLeaveRoomForProblems(t *testing.T) {
	const from, panel = 308, 598
	for problems := range 9 {
		for _, path := range []bool{false, true} {
			bottom := float32(from+sampleHeight+2*sampleGap) + float32(themeRows(panel-from, path, problems))*themeRow
			if path {
				bottom += pathHeight
			}
			if problems > 0 {
				bottom += problemsTitle + float32(min(problems, mostProblems))*problemHeight
			}
			if bottom > panel {
				t.Errorf("%d problems, path %v: the page ends at %v of %v", problems, path, bottom, panel)
			}
		}
	}
	if got := themeRows(0, true, 9); got != 1 {
		t.Errorf("%d rows without room", got)
	}
}

func TestGroundOfTheSampleFillsIt(t *testing.T) {
	sample := rect{300, 420, 480, sampleHeight}
	for _, detail := range []int{1, 2} {
		c := &canvas{dst: ebiten.NewImage(1024*detail, 768*detail), detail: detail, origin: sim.Vec2{X: -sample.x, Y: -sample.y}}
		got := c.pixels(c.inSight(0, 0, sample.w, sample.h))
		want := image.Rect(300*detail, 420*detail, 780*detail, (420+sampleHeight)*detail)
		if got != want {
			t.Errorf("detail %d: the ground is at %v, want %v", detail, got, want)
		}
	}
}
