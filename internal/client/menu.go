package client

import (
	"image/color"
	"slices"
	"strconv"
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
	number *int           // digits change this number
	lo, hi int
	after  func() // is called when digits have changed the number, may be nil
}

// menu is a list of rows driven by the keyboard and the mouse.
type menu struct {
	title  string
	rows   []row
	back   func()
	chosen int
	cursor [2]int
	digits string // of the number that is being typed
	typing int    // its row and one more, or 0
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
	if r.number != nil {
		m.typeNumber(ebiten.AppendInputChars(nil), repeated(ebiten.KeyBackspace))
	}
	left := over >= 0 && inpututil.IsMouseButtonJustPressed(ebiten.MouseButtonLeft)
	right := over >= 0 && inpututil.IsMouseButtonJustPressed(ebiten.MouseButtonRight)
	switch {
	case m.typing == m.chosen+1 && inpututil.IsKeyJustPressed(ebiten.KeyEnter):
		m.typing = 0
	case r.change != nil && repeated(ebiten.KeyArrowLeft) || r.change != nil && right:
		m.typing = 0
		r.change(-1)
	case r.change != nil && (repeated(ebiten.KeyArrowRight) || left):
		m.typing = 0
		r.change(1)
	case r.act != nil && (left || inpututil.IsKeyJustPressed(ebiten.KeyEnter) || inpututil.IsKeyJustPressed(ebiten.KeyNumpadEnter)):
		click()
		r.act()
	case m.back != nil && inpututil.IsKeyJustPressed(ebiten.KeyEscape):
		m.back()
	}
}

// typeNumber changes the number of the chosen row. The first digit begins a new
// number, and it ends when the player goes to another row.
func (m *menu) typeNumber(typed []rune, backspace bool) {
	r := &m.rows[m.chosen]
	begun := m.typing == m.chosen+1
	if !begun {
		m.digits = ""
	}
	before := *r.number
	for _, c := range typed {
		if c >= '0' && c <= '9' && len(m.digits) < 6 {
			m.digits += string(c)
			m.typing = m.chosen + 1
		}
	}
	if backspace {
		if !begun {
			m.digits = strconv.Itoa(*r.number)
		}
		m.digits = m.digits[:max(0, len(m.digits)-1)]
		m.typing = m.chosen + 1
	}
	if m.typing != m.chosen+1 {
		return
	}
	n, _ := strconv.Atoi(m.digits) // nothing is zero
	if *r.number = max(r.lo, min(r.hi, n)); *r.number != before && r.after != nil {
		r.after()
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
			if r.number != nil && m.typing == i+1 {
				value = m.digits + "_"
			}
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
	if m.rows[m.chosen].number != nil {
		drawText(dst, a.sprites.get("font_small"), a.tr("Arrows change the number, digits set it"), x+menuWidth/2, y+4, alignCenter, fade(0.6))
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
