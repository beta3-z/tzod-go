package client

import (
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

func (c *canvas) panel(r rect) {
	k, look := float32(c.scale()), c.sprites.look()
	fillRect(c, r, look.boxBack)
	vector.StrokeRect(c.dst, r.x*k, r.y*k, r.w*k, r.h*k, 2*k, look.boxEdge, false)
}

func yesNo(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}

func shorten(s string, limit int) string {
	if r := []rune(s); len(r) > limit {
		return strings.TrimSpace(string(r[:limit-2])) + ".."
	}
	return s
}
