package client

import (
	"image"
	"strings"
	"testing"

	"tzod/internal/sim"
)

func TestLettersHaveTheirOwnWidth(t *testing.T) {
	font := measured(image.Pt(64, 20), parseMeta("xframes = 4\nxscale = 0.5\nadvances = 4 10 6 99"))
	if font.advances != nil {
		t.Error("a letter wider than its cell is taken")
	}
	font = measured(image.Pt(64, 20), parseMeta("xframes = 4\nxscale = 0.5\nadvances = 4 10 6 8 8 8"))
	if len(font.advances) != 4 || textWidth(font, "!\"#") != 12 {
		t.Errorf("widths %v, the text has %v", font.advances, textWidth(font, "!\"#"))
	}
	if old := measured(image.Pt(28, 10), parseMeta("xframes = 4")); textWidth(old, "abc") != 18 {
		t.Errorf("a usual font has %v", textWidth(old, "abc"))
	}
}

func TestMilitaryKnowsEveryLetterOfTheGame(t *testing.T) {
	own := must(loadPictures(testData, "themes/"+usualTheme))
	for _, name := range []string{"hud_small", "hud_title", "menu_text"} {
		font := own[name]
		for _, r := range "AZaz09:АЯаяЁё«»" {
			if i := cp1251(r) - font.leadChar; i >= len(font.advances) || font.advances[i] <= 0 {
				t.Errorf("%s has no %c", name, r)
			}
		}
		if narrow, wide := textWidth(font, strings.Repeat("i", 9)), textWidth(font, strings.Repeat("W", 9)); narrow >= wide {
			t.Errorf("%s: all letters have one width", name)
		}
	}
}

func TestHealthHasItsColour(t *testing.T) {
	if stateOf(1) != sound || stateOf(0.5) != hurting || stateOf(0.2) != dying {
		t.Error("wrong colours of health")
	}
}

func TestShadeFallsAwayFromTheLight(t *testing.T) {
	var s shade
	s.block(sim.Vec2{X: 48, Y: 48})
	lo, hi := sim.Vec2{X: 999, Y: 999}, sim.Vec2{}
	for _, v := range s.vertices {
		lo = sim.Vec2{X: min(lo.X, v.DstX), Y: min(lo.Y, v.DstY)}
		hi = sim.Vec2{X: max(hi.X, v.DstX), Y: max(hi.Y, v.DstY)}
	}
	if want := (sim.Vec2{X: 16, Y: 16}); lo != want {
		t.Errorf("the shade begins at %v", lo)
	}
	if want := (sim.Vec2{X: 64, Y: 64}).Add(shadeReach).Mul(0.5); hi != want {
		t.Errorf("the shade ends at %v, want %v", hi, want)
	}
}
