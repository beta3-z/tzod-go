package client

import (
	"image/color"
	"slices"
	"strings"
	"unicode"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"
	"github.com/hajimehoshi/ebiten/v2/vector"
)

// row is a line of a menu.
type row struct {
	label  string
	value  func() string
	change func(step int) // left and right
	act    func()         // enter
	edit   *string        // typing changes this text
}

// menu is a list of rows driven by the keyboard and the mouse.
type menu struct {
	title  string
	rows   []row
	back   func()
	chosen int
	cursor [2]int
}

const (
	menuRow   = 34
	menuWidth = 640
)

func (m *menu) place(width, height int) (x, y float32) {
	return (float32(width) - menuWidth) / 2, (float32(height)-float32(len(m.rows)*menuRow))/2 + 40
}

func repeated(key ebiten.Key) bool {
	const delay, interval = 24, 4
	d := inpututil.KeyPressDuration(key)
	return d == 1 || d >= delay && (d-delay)%interval == 0
}

func (m *menu) update(width, height int, sounds *soundBank) {
	click := func() { sounds.play("misc/beep", sounds.listener) }
	if repeated(ebiten.KeyArrowDown) || repeated(ebiten.KeyTab) {
		m.chosen = (m.chosen + 1) % len(m.rows)
	}
	if repeated(ebiten.KeyArrowUp) {
		m.chosen = (m.chosen + len(m.rows) - 1) % len(m.rows)
	}
	x, y := m.place(width, height)
	cx, cy := ebiten.CursorPosition()
	over := -1
	if fx, fy := float32(cx)-x, float32(cy)-y; fx >= 0 && fx < menuWidth && fy >= 0 {
		if i := int(fy) / menuRow; i < len(m.rows) {
			over = i
		}
	}
	if at := [2]int{cx, cy}; at != m.cursor {
		m.cursor = at
		if over >= 0 {
			m.chosen = over
		}
	}
	r := &m.rows[m.chosen]
	if r.edit != nil {
		edit(r.edit, 60)
	}
	left := over >= 0 && inpututil.IsMouseButtonJustPressed(ebiten.MouseButtonLeft)
	right := over >= 0 && inpututil.IsMouseButtonJustPressed(ebiten.MouseButtonRight)
	switch {
	case r.change != nil && repeated(ebiten.KeyArrowLeft) || r.change != nil && right:
		r.change(-1)
	case r.change != nil && (repeated(ebiten.KeyArrowRight) || left):
		r.change(1)
	case r.act != nil && (left || inpututil.IsKeyJustPressed(ebiten.KeyEnter) || inpututil.IsKeyJustPressed(ebiten.KeyNumpadEnter)):
		click()
		r.act()
	case m.back != nil && inpututil.IsKeyJustPressed(ebiten.KeyEscape):
		m.back()
	}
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

func (m *menu) draw(dst *ebiten.Image, a *assets) {
	size := dst.Bounds().Size()
	font := a.sprites.get("font_default")
	x, y := m.place(size.X, size.Y)
	panel(dst, x-20, y-60, menuWidth+40, float32(len(m.rows)*menuRow)+80)
	drawText(dst, font, a.tr(m.title), x+menuWidth/2, y-46, alignCenter, tint{0.7, 1, 0.7, 1})
	for i, r := range m.rows {
		tone := fade(0.65)
		if i == m.chosen {
			vector.FillRect(dst, x-10, y, menuWidth+20, menuRow-4, color.RGBA{60, 90, 60, 200}, false)
			tone = opaque
		}
		ty := y + (menuRow-4-font.height)/2
		switch {
		case r.edit != nil:
			text := []rune(*r.edit)
			if i == m.chosen {
				text = append(text, '_')
			}
			const visible = 24
			text = text[max(0, len(text)-visible):]
			drawText(dst, font, a.tr(r.label), x, ty, alignLeft, tone)
			drawText(dst, font, string(text), x+menuWidth, ty, alignRight, tone)
		case r.value != nil:
			value := r.value()
			if r.change != nil {
				value = "< " + value + " >"
			}
			drawText(dst, font, a.tr(r.label), x, ty, alignLeft, tone)
			drawText(dst, font, value, x+menuWidth, ty, alignRight, tone)
		default:
			drawText(dst, font, a.tr(r.label), x+menuWidth/2, ty, alignCenter, tone)
		}
		y += menuRow
	}
}

// choice changes a value from a list.
func choice[T comparable](value *T, list []T) func(int) {
	return func(step int) {
		i := max(0, slices.Index(list, *value))
		*value = list[(i+step+len(list))%len(list)]
	}
}

func clampStep(value *int, lo, hi, step int) func(int) {
	return func(k int) { *value = max(lo, min(hi, *value+k*step)) }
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
