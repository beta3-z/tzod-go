package client

import (
	"image/color"
	"strings"
	"unicode"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"
	"github.com/hajimehoshi/ebiten/v2/vector"
)

func repeated(key ebiten.Key) bool {
	const delay, interval = 24, 4
	d := inpututil.KeyPressDuration(key)
	return d == 1 || d >= delay && (d-delay)%interval == 0
}

// edit lets the player type a text.
func edit(text *string, limit int) {
	runes := []rune(*text)
	for _, r := range ebiten.AppendInputChars(nil) {
		if unicode.IsPrint(r) && len(runes) < limit {
			runes = append(runes, r)
		}
	}
	if repeated(ebiten.KeyBackspace) && len(runes) > 0 {
		runes = runes[:len(runes)-1]
	}
	*text = string(runes)
}

func panel(dst *ebiten.Image, x, y, w, h float32) {
	vector.FillRect(dst, x, y, w, h, color.RGBA{12, 18, 12, 215}, false)
	vector.StrokeRect(dst, x, y, w, h, 2, color.RGBA{90, 130, 90, 255}, false)
}

func yesNo(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}

// shorten cuts a long text in the middle of the menu.
func shorten(s string, limit int) string {
	if r := []rune(s); len(r) > limit {
		return strings.TrimSpace(string(r[:limit-2])) + ".."
	}
	return s
}
