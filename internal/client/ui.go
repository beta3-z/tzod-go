package client

import (
	"image/color"
	"math"
	"slices"
	"strconv"
	"unicode"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"
	"github.com/hajimehoshi/ebiten/v2/vector"
)

type mouseButton struct{ down, pressed, released bool }

type input struct {
	x, y                float32
	left, right, middle mouseButton
	wheelX, wheelY      float32
	held, pressed       func(ebiten.Key) bool
	typed               []rune
	keys                []ebiten.Key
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

func (in input) without(key ebiten.Key) input {
	held, pressed := in.held, in.pressed
	in.held = func(k ebiten.Key) bool { return k != key && held(k) }
	in.pressed = func(k ebiten.Key) bool { return k != key && pressed(k) }
	in.keys = slices.DeleteFunc(slices.Clone(in.keys), func(k ebiten.Key) bool { return k == key })
	in.typed = nil
	return in
}

func (in *input) command() bool { return in.held(ebiten.KeyControl) || in.held(ebiten.KeyMeta) }

type rect struct{ x, y, w, h float32 }

func (r rect) has(x, y float32) bool { return x >= r.x && y >= r.y && x < r.x+r.w && y < r.y+r.h }

func (r rect) shrink(d float32) rect { return rect{r.x + d, r.y + d, r.w - 2*d, r.h - 2*d} }

type ui struct {
	*assets
	in      input
	picture []func(dst *canvas)
	over    bool
	grabbed bool
	focus   string
	digits  string
	whole   bool
	tip     string
	modal   bool
	clicked bool
	sliding string

	nav    bool
	byKeys bool
	spot   int
	spots  []rect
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
		u.byKeys = true
		return
	}
	from := u.before[u.spot]
	best := float32(math.MaxFloat32)
	for i, r := range u.before {
		x, y := r.x+r.w/2-from.x-from.w/2, r.y+r.h/2-from.y-from.h/2
		along, across := x*dx+y*dy, abs(x*dy)+abs(y*dx)
		if dy != 0 && r.x < from.x+from.w && from.x < r.x+r.w {
			across = 0
		}
		if along < 1 {
			continue
		}
		if way := along + 3*across; way < best {
			best, u.spot = way, i
		}
	}
}

func (u *ui) choose(r rect) (chosen, pressed bool) {
	if !u.nav {
		return false, false
	}
	i := len(u.spots)
	u.spots = append(u.spots, r)
	if u.byKeys && i == u.spot && u.focus == "" {
		if u.in.pressed(ebiten.KeyEnter) || u.in.pressed(ebiten.KeySpace) {
			u.in.pressed = func(ebiten.Key) bool { return false }
			return true, true
		}
		return true, false
	}
	return false, false
}

func (u *ui) draw(f func(dst *canvas)) { u.picture = append(u.picture, f) }

func (u *ui) show(dst *canvas) {
	for _, f := range u.picture {
		f(dst)
	}
}

func fillRect(dst *canvas, r rect, c color.Color) {
	k := float32(dst.scale())
	vector.FillRect(dst.dst, r.x*k, r.y*k, r.w*k, r.h*k, c, false)
}

func strokeRect(dst *canvas, r rect, c color.Color) {
	k := float32(dst.scale())
	vector.StrokeRect(dst.dst, (r.x+0.5)*k, (r.y+0.5)*k, (r.w-1)*k, (r.h-1)*k, k, c, false)
}

func (u *ui) panel(r rect) {
	look := u.sprites.look()
	if r.has(u.in.x, u.in.y) {
		u.over = true
		if u.in.left.pressed || u.in.right.pressed || u.in.middle.pressed {
			u.grabbed = true
			u.focus = ""
		}
	}
	u.draw(func(dst *canvas) {
		fillRect(dst, r, look.back)
		strokeRect(dst, r, look.edge)
	})
}

func (u *ui) font() *sprite { return u.sprites.text() }

func (u *ui) label(x, y float32, text string, a align, tone tint) {
	u.draw(func(dst *canvas) { dst.write(u.font(), text, x, y, a, tone) })
}

func (u *ui) fit(text string, width float32) string {
	return fitted(u.font(), text, width)
}

func fitted(font *sprite, text string, width float32) string {
	for n := len([]rune(text)) - 1; n >= 3 && textWidth(font, text) > width; n-- {
		text = shorten(text, n)
	}
	return text
}

func (u *ui) press(r rect, on bool, tip string) (pressed bool) {
	look := u.sprites.look()
	chosen, byKey := u.choose(r)
	over := r.has(u.in.x, u.in.y) && !u.modal && !u.byKeys
	if over && tip != "" {
		u.tip = tip
	}
	u.draw(func(dst *canvas) {
		c := look.button
		switch {
		case on:
			c = look.active
		case over || chosen:
			c = look.hover
		}
		fillRect(dst, r, c)
		if look.pressed {
			fillRect(dst, rect{r.x, r.y, r.w, 1}, color.NRGBA{255, 236, 200, 26})
			fillRect(dst, rect{r.x, r.y + r.h - 1, r.w, 1}, color.NRGBA{0, 0, 0, 90})
			if over || on {
				fillRect(dst, rect{r.x, r.y, 2, r.h}, look.chosen)
			}
		}
		if chosen {
			strokeRect(dst, r, look.chosen)
			strokeRect(dst, r.shrink(1), look.chosen)
		} else if over && !look.pressed {
			strokeRect(dst, r, look.edge)
		}
	})
	if byKey || over && u.in.left.pressed {
		u.clicked = true
		return true
	}
	return false
}

func (u *ui) bigButton(r rect, text string, on bool, tip string) bool {
	pressed := u.press(r, on, tip)
	font := u.sprites.title()
	text = fitted(font, text, r.w-8)
	u.draw(func(dst *canvas) {
		dst.write(font, text, r.x+r.w/2, r.y+(r.h-font.height)/2, alignCenter, opaque)
	})
	return pressed
}

func (u *ui) slider(id string, r rect, value *int, most int) (changed bool) {
	look := u.sprites.look()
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
	u.draw(func(dst *canvas) {
		line := rect{r.x, r.y + r.h/2 - 4, r.w, 8}
		fillRect(dst, line, look.field)
		fillRect(dst, rect{line.x, line.y, line.w * part, line.h}, look.active)
		fillRect(dst, rect{r.x + r.w*part - 5, r.y + 3, 10, r.h - 6}, look.chosen)
	})
	return *value != before
}

func (u *ui) button(r rect, text string, on bool, tip string) bool {
	pressed := u.press(r, on, tip)
	u.label(r.x+r.w/2, r.y+(r.h-u.font().height)/2, u.fit(text, r.w-4), alignCenter, opaque)
	return pressed
}

func (u *ui) picturePress(r rect, on bool, tip string, picture func(dst *canvas, r rect)) bool {
	pressed := u.press(r, on, tip)
	u.draw(func(dst *canvas) { picture(dst, r) })
	return pressed
}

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

func (u *ui) typedStepper(id string, r rect, value *int, lo, hi int, shown string) (typed bool, k int) {
	look := u.sprites.look()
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
			u.in.pressed = func(ebiten.Key) bool { return false }
		}
	}
	u.draw(func(dst *canvas) {
		fillRect(dst, middle, look.field)
		switch {
		case chosen:
			strokeRect(dst, middle, look.chosen)
		case focused:
			strokeRect(dst, middle, look.active)
		case over:
			strokeRect(dst, middle, look.edge)
		}
	})
	text, tone := shown, opaque
	if focused {
		if text = u.digits + "_"; u.whole {
			text, tone = u.digits, u.sprites.look().caption
		}
	}
	return *value != before, u.stepper(r, text, tone)
}

func (u *ui) field(id string, r rect, text *string, limit int) (changed bool) {
	return u.textField(id, r, text, limit, false)
}

func (u *ui) secret(id string, r rect, text *string, limit int) (changed bool) {
	return u.textField(id, r, text, limit, true)
}

func (u *ui) textField(id string, r rect, text *string, limit int, hidden bool) (changed bool) {
	look := u.sprites.look()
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
			u.in.pressed = func(ebiten.Key) bool { return false }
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
	for len(shown) > 1 && textWidth(u.font(), string(shown)) > r.w-8 {
		shown = shown[1:]
	}
	u.draw(func(dst *canvas) {
		fillRect(dst, r, look.field)
		edge := look.edge
		if focused {
			edge = look.active
		} else if chosen {
			edge = look.chosen
		}
		strokeRect(dst, r, edge)
	})
	u.label(r.x+4, r.y+(r.h-u.font().height)/2, string(shown), alignLeft, opaque)
	return changed
}

func (u *ui) window(width, height, w, h float32, title string) rect {
	r := rect{(width - w) / 2, (height - h) / 2, w, h}
	u.draw(func(dst *canvas) { fillRect(dst, rect{0, 0, width, height}, color.RGBA{0, 0, 0, 140}) })
	u.modal = false
	u.panel(r)
	u.over, u.grabbed = true, true
	u.label(r.x+r.w/2, r.y+12, title, alignCenter, u.sprites.look().title)
	return rect{r.x + 16, r.y + 36, r.w - 32, r.h - 52}
}

func (u *ui) showTip(width float32) {
	look := u.sprites.look()
	if u.tip == "" {
		return
	}
	text, x, y := u.tip, u.in.x+14, u.in.y+18
	w := textWidth(u.font(), text) + 10
	x = max(0, min(x, width-w))
	u.draw(func(dst *canvas) {
		fillRect(dst, rect{x, y, w, u.font().height + 8}, look.field)
		strokeRect(dst, rect{x, y, w, u.font().height + 8}, look.edge)
		dst.write(u.font(), text, x+5, y+4, alignLeft, opaque)
	})
}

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
