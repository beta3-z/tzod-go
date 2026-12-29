package client

import (
	"image/color"
	"math"
	"strconv"
	"unicode"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"
	"github.com/hajimehoshi/ebiten/v2/vector"
)

// button of the mouse.
type mouseButton struct{ down, pressed, released bool }

// input is what the player does during one tick.
type input struct {
	x, y                float32
	left, right, middle mouseButton
	wheelX, wheelY      float32
	held, pressed       func(ebiten.Key) bool
	typed               []rune
	keys                []ebiten.Key // pressed right now
}

func readInput() input {
	read := func(b ebiten.MouseButton) mouseButton {
		return mouseButton{ebiten.IsMouseButtonPressed(b), inpututil.IsMouseButtonJustPressed(b), inpututil.IsMouseButtonJustReleased(b)}
	}
	x, y := ebiten.CursorPosition()
	wx, wy := ebiten.Wheel()
	return input{
		x: float32(x), y: float32(y), wheelX: float32(wx), wheelY: float32(wy),
		left: read(ebiten.MouseButtonLeft), right: read(ebiten.MouseButtonRight), middle: read(ebiten.MouseButtonMiddle),
		held: ebiten.IsKeyPressed, pressed: repeated, typed: ebiten.AppendInputChars(nil), keys: inpututil.AppendJustPressedKeys(nil),
	}
}

// command reports whether the key of shortcuts is held.
func (in *input) command() bool { return in.held(ebiten.KeyControl) || in.held(ebiten.KeyMeta) }

type rect struct{ x, y, w, h float32 }

func (r rect) has(x, y float32) bool { return x >= r.x && y >= r.y && x < r.x+r.w && y < r.y+r.h }

func (r rect) shrink(d float32) rect { return rect{r.x + d, r.y + d, r.w - 2*d, r.h - 2*d} }

// ui makes panels with buttons. They are described anew every tick: a function
// of a button tells whether it has been pressed and remembers how to draw it.
type ui struct {
	*assets
	in      input
	picture []func(dst *ebiten.Image)
	over    bool   // the mouse is over a panel
	grabbed bool   // the mouse was pressed over a panel
	focus   string // name of the text field that is typed in
	digits  string // of the number that is typed in
	whole   bool   // the next digit replaces the number
	tip     string
	modal   bool // only the last window works
	clicked bool // a button has been pressed
	sliding string

	// Buttons can be chosen by arrows, if nav is set.
	nav    bool
	byKeys bool   // the keyboard was used after the mouse
	spot   int    // the chosen one
	spots  []rect // all of them on this and on the previous tick
	before []rect
}

func (u *ui) begin(in input) {
	if in.x != u.in.x || in.y != u.in.y || in.left.pressed {
		u.byKeys = false
	}
	u.in, u.picture, u.over, u.tip = in, u.picture[:0], false, ""
	u.before, u.spots = u.spots, u.before[:0]
	if u.nav && u.focus == "" {
		u.walk()
	}
	if in.left.pressed || in.right.pressed || in.middle.pressed {
		u.grabbed = false
	}
}

// walk goes to the nearest button in the direction of an arrow.
func (u *ui) walk() {
	var dx, dy float32
	switch {
	case u.in.pressed(ebiten.KeyArrowUp):
		dy = -1
	case u.in.pressed(ebiten.KeyArrowDown):
		dy = 1
	case u.in.pressed(ebiten.KeyArrowLeft):
		dx = -1
	case u.in.pressed(ebiten.KeyArrowRight):
		dx = 1
	case u.in.pressed(ebiten.KeyTab):
		if u.byKeys && len(u.before) > 0 {
			u.spot = (u.spot + 1) % len(u.before)
		}
		u.byKeys = true
		return
	default:
		return
	}
	if u.spot >= len(u.before) {
		u.spot = 0
	}
	if !u.byKeys || len(u.before) == 0 {
		u.byKeys = true // the first press only shows where we are
		return
	}
	from := u.before[u.spot]
	best := float32(math.MaxFloat32)
	for i, r := range u.before {
		x, y := r.x+r.w/2-from.x-from.w/2, r.y+r.h/2-from.y-from.h/2
		along, across := x*dx+y*dy, abs(x*dy)+abs(y*dx)
		if dy != 0 && r.x < from.x+from.w && from.x < r.x+r.w {
			across = 0 // straight above or below
		}
		if along < 1 {
			continue
		}
		if way := along + 3*across; way < best {
			best, u.spot = way, i
		}
	}
}

// choose registers a button and reports whether the keyboard has chosen it,
// and whether it is pressed by the keyboard.
func (u *ui) choose(r rect) (chosen, pressed bool) {
	if !u.nav {
		return false, false
	}
	i := len(u.spots)
	u.spots = append(u.spots, r)
	if u.byKeys && i == u.spot && u.focus == "" {
		if u.in.pressed(ebiten.KeyEnter) || u.in.pressed(ebiten.KeySpace) {
			u.in.pressed = func(ebiten.Key) bool { return false } // the key is used
			return true, true
		}
		return true, false
	}
	return false, false
}

func (u *ui) draw(f func(dst *ebiten.Image)) { u.picture = append(u.picture, f) }

func (u *ui) show(dst *ebiten.Image) {
	for _, f := range u.picture {
		f(dst)
	}
}

var (
	uiBack   = color.RGBA{18, 24, 20, 240}
	uiEdge   = color.RGBA{70, 95, 78, 255}
	uiButton = color.RGBA{44, 58, 49, 255}
	uiHover  = color.RGBA{64, 86, 71, 255}
	uiActive = color.RGBA{36, 118, 128, 255}
	uiField  = color.RGBA{8, 11, 9, 255}
	uiChosen = color.RGBA{120, 235, 245, 255}
)

func fillRect(dst *ebiten.Image, r rect, c color.Color) {
	vector.FillRect(dst, r.x, r.y, r.w, r.h, c, false)
}

func strokeRect(dst *ebiten.Image, r rect, c color.Color) {
	vector.StrokeRect(dst, r.x+0.5, r.y+0.5, r.w-1, r.h-1, 1, c, false)
}

func (u *ui) panel(r rect) {
	if r.has(u.in.x, u.in.y) {
		u.over = true
		if u.in.left.pressed || u.in.right.pressed || u.in.middle.pressed {
			u.grabbed = true
			u.focus = ""
		}
	}
	u.draw(func(dst *ebiten.Image) {
		fillRect(dst, r, uiBack)
		strokeRect(dst, r, uiEdge)
	})
}

func (u *ui) font() *sprite { return u.sprites.get("font_small") }

func (u *ui) label(x, y float32, text string, a align, tone tint) {
	u.draw(func(dst *ebiten.Image) { drawText(dst, u.font(), text, x, y, a, tone) })
}

// fit cuts a text to the width.
func (u *ui) fit(text string, width float32) string {
	return shorten(text, max(3, int(width/(u.font().width-1))))
}

// press is the common part of all buttons.
func (u *ui) press(r rect, on bool, tip string) (pressed bool) {
	chosen, byKey := u.choose(r)
	over := r.has(u.in.x, u.in.y) && !u.modal && !u.byKeys
	if over && tip != "" {
		u.tip = tip
	}
	u.draw(func(dst *ebiten.Image) {
		c := uiButton
		switch {
		case on:
			c = uiActive
		case over || chosen:
			c = uiHover
		}
		fillRect(dst, r, c)
		if chosen {
			strokeRect(dst, r, uiChosen)
			strokeRect(dst, r.shrink(1), uiChosen)
		} else if over {
			strokeRect(dst, r, uiEdge)
		}
	})
	if byKey || over && u.in.left.pressed {
		u.clicked = true
		return true
	}
	return false
}

// bigButton has large letters.
func (u *ui) bigButton(r rect, text string, on bool, tip string) bool {
	pressed := u.press(r, on, tip)
	font := u.sprites.get("font_default")
	text = shorten(text, max(3, int(r.w/(font.width-1))))
	u.draw(func(dst *ebiten.Image) {
		drawText(dst, font, text, r.x+r.w/2, r.y+(r.h-font.height)/2, alignCenter, opaque)
	})
	return pressed
}

// slider sets a number by the mouse.
func (u *ui) slider(id string, r rect, value *int, most int) (changed bool) {
	if r.has(u.in.x, u.in.y) && u.in.left.pressed {
		u.sliding = id
	}
	if !u.in.left.down {
		u.sliding = ""
	}
	before := *value
	if u.sliding == id {
		*value = max(0, min(most, int((u.in.x-r.x)/r.w*float32(most)+0.5)))
	}
	part := float32(*value) / float32(most)
	u.draw(func(dst *ebiten.Image) {
		line := rect{r.x, r.y + r.h/2 - 4, r.w, 8}
		fillRect(dst, line, uiField)
		fillRect(dst, rect{line.x, line.y, line.w * part, line.h}, uiActive)
		fillRect(dst, rect{r.x + r.w*part - 5, r.y + 3, 10, r.h - 6}, uiChosen)
	})
	return *value != before
}

func (u *ui) button(r rect, text string, on bool, tip string) bool {
	pressed := u.press(r, on, tip)
	u.label(r.x+r.w/2, r.y+(r.h-u.font().height)/2, u.fit(text, r.w), alignCenter, opaque)
	return pressed
}

func (u *ui) picturePress(r rect, on bool, tip string, picture func(dst *ebiten.Image, r rect)) bool {
	pressed := u.press(r, on, tip)
	u.draw(func(dst *ebiten.Image) { picture(dst, r) })
	return pressed
}

// stepper shows a value between two buttons and returns -1, 0 or 1.
func (u *ui) stepper(r rect, value string, tone tint) int {
	less := u.button(rect{r.x, r.y, r.h, r.h}, "-", false, "")
	more := u.button(rect{r.x + r.w - r.h, r.y, r.h, r.h}, "+", false, "")
	u.label(r.x+r.w/2, r.y+(r.h-u.font().height)/2, value, alignCenter, tone)
	k := 1
	if u.in.held(ebiten.KeyShift) {
		k = 10
	}
	switch {
	case less:
		return -k
	case more:
		return k
	}
	return 0
}

// number is a stepper that can also be typed in after a click on the value.
// Other text may be shown while it is not. It returns true when the value has
// changed.
func (u *ui) number(id string, r rect, value *int, lo, hi int, shown string) (changed bool) {
	typed, k := u.typedStepper(id, r, value, lo, hi, shown)
	if k != 0 {
		before := *value
		*value = max(lo, min(hi, *value+k))
		u.digits, u.whole = strconv.Itoa(*value), true
		typed = typed || *value != before
	}
	return typed
}

// typedStepper tells separately whether the value has been typed and which
// button has been pressed.
func (u *ui) typedStepper(id string, r rect, value *int, lo, hi int, shown string) (typed bool, k int) {
	before := *value
	middle := rect{r.x + r.h + 2, r.y, r.w - 2*r.h - 4, r.h}
	chosen, byKey := u.choose(middle)
	over := middle.has(u.in.x, u.in.y) && !u.modal && !u.byKeys
	if byKey || over && u.in.left.pressed {
		u.focus, u.digits, u.whole = id, strconv.Itoa(*value), true
	}
	focused := u.focus == id && !u.modal
	if focused {
		for _, c := range u.in.typed {
			if c < '0' || c > '9' || u.in.command() {
				continue
			}
			if u.whole {
				u.digits, u.whole = "", false
			}
			if len(u.digits) < 6 {
				u.digits += string(c)
			}
		}
		if u.in.pressed(ebiten.KeyBackspace) {
			u.digits = u.digits[:max(0, len(u.digits)-1)]
			if u.whole {
				u.digits, u.whole = "", false
			}
		}
		if n, err := strconv.Atoi(u.digits); err == nil {
			*value = max(lo, min(hi, n))
		}
		if u.in.pressed(ebiten.KeyEnter) || u.in.pressed(ebiten.KeyEscape) {
			focused, u.focus = false, ""
			u.in.pressed = func(ebiten.Key) bool { return false } // the key is used
		}
	}
	u.draw(func(dst *ebiten.Image) {
		fillRect(dst, middle, uiField)
		switch {
		case chosen:
			strokeRect(dst, middle, uiChosen)
		case focused:
			strokeRect(dst, middle, uiActive)
		case over:
			strokeRect(dst, middle, uiEdge)
		}
	})
	text, tone := shown, opaque
	if focused {
		if text = u.digits + "_"; u.whole {
			text, tone = u.digits, tint{0.4, 0.95, 1, 1}
		}
	}
	return *value != before, u.stepper(r, text, tone)
}

// field is a line of text. It returns true when the text has changed.
func (u *ui) field(id string, r rect, text *string, limit int) (changed bool) {
	return u.textField(id, r, text, limit, false)
}

// secret is a field for a password.
func (u *ui) secret(id string, r rect, text *string, limit int) (changed bool) {
	return u.textField(id, r, text, limit, true)
}

func (u *ui) textField(id string, r rect, text *string, limit int, hidden bool) (changed bool) {
	chosen, byKey := u.choose(r)
	over := r.has(u.in.x, u.in.y) && !u.modal
	if byKey || over && u.in.left.pressed {
		u.focus = id
	}
	focused := u.focus == id && !u.modal
	if focused {
		before := *text
		runes := []rune(*text)
		if !u.in.command() {
			for _, c := range u.in.typed {
				if unicode.IsPrint(c) && len(runes) < limit {
					runes = append(runes, c)
				}
			}
		}
		if u.in.pressed(ebiten.KeyBackspace) && len(runes) > 0 {
			runes = runes[:len(runes)-1]
			if u.in.command() {
				runes = nil
			}
		}
		*text = string(runes)
		changed = *text != before
		if u.in.pressed(ebiten.KeyEnter) || u.in.pressed(ebiten.KeyEscape) {
			u.focus = ""
			u.in.pressed = func(ebiten.Key) bool { return false } // the key is used
		}
	}
	shown := []rune(*text)
	if hidden {
		for i := range shown {
			shown[i] = '*'
		}
	}
	if focused {
		shown = append(shown, '_')
	}
	if n := int((r.w - 8) / (u.font().width - 1)); len(shown) > n {
		shown = shown[len(shown)-n:]
	}
	u.draw(func(dst *ebiten.Image) {
		fillRect(dst, r, uiField)
		edge := uiEdge
		if focused {
			edge = uiActive
		} else if chosen {
			edge = uiChosen
		}
		strokeRect(dst, r, edge)
	})
	u.label(r.x+4, r.y+(r.h-u.font().height)/2, string(shown), alignLeft, opaque)
	return changed
}

// window is a panel in the middle that must be answered first.
func (u *ui) window(width, height, w, h float32, title string) rect {
	r := rect{(width - w) / 2, (height - h) / 2, w, h}
	u.draw(func(dst *ebiten.Image) { fillRect(dst, rect{0, 0, width, height}, color.RGBA{0, 0, 0, 140}) })
	u.modal = false
	u.panel(r)
	u.over, u.grabbed = true, true
	u.label(r.x+r.w/2, r.y+12, title, alignCenter, tint{0.7, 1, 0.7, 1})
	return rect{r.x + 16, r.y + 36, r.w - 32, r.h - 52}
}

// showTip draws the explanation of what is under the mouse.
func (u *ui) showTip(width float32) {
	if u.tip == "" {
		return
	}
	text, x, y := u.tip, u.in.x+14, u.in.y+18
	w := textWidth(u.font(), text) + 10
	x = max(0, min(x, width-w))
	u.draw(func(dst *ebiten.Image) {
		fillRect(dst, rect{x, y, w, u.font().height + 8}, uiField)
		strokeRect(dst, rect{x, y, w, u.font().height + 8}, uiEdge)
		drawText(dst, u.font(), text, x+5, y+4, alignLeft, opaque)
	})
}

// scrolled moves the offset of a list by the wheel.
func (u *ui) scrolled(r rect, offset *int, rows, visible int) {
	if r.has(u.in.x, u.in.y) && u.in.wheelY != 0 {
		*offset -= int(u.in.wheelY * 2)
		if u.in.wheelY > 0 && u.in.wheelY < 0.5 {
			*offset--
		} else if u.in.wheelY < 0 && u.in.wheelY > -0.5 {
			*offset++
		}
	}
	*offset = max(0, min(*offset, rows-visible))
}
