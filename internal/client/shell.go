package client

import (
	"image/color"

	"github.com/hajimehoshi/ebiten/v2"

	"tzod/internal/sim"
)

// page draws a screen of the menu and does what the player asks for.
type page func(*shell)

// shell shows the pages of the menu.
type shell struct {
	ui
	a             *app
	width, height float32
	filter        string
	scroll        int
	reveal        bool // scroll to what is chosen
	tab           int
	from          page   // where the settings have been opened
	binding       action // waits for a key
	place         int
	spin          float64
}

func (a *app) open(p page) {
	a.menu, a.notice, a.chat = p, "", nil
	s := &a.shell
	s.focus, s.binding, s.filter, s.scroll, s.spot, s.byKeys, s.reveal = "", "", "", 0, 0, false, true
}

func (s *shell) update(in input, width, height int) {
	s.width, s.height = float32(width), float32(height)
	s.assets.previews.busy = false
	s.spin += 1. / sim.TickRate
	s.nav = s.binding == ""
	s.begin(in)
	s.a.menu(s)
	s.showTip(s.width)
	if s.clicked && s.sounds != nil {
		s.sounds.play("misc/beep", s.sounds.listener)
	}
	s.clicked = false
}

// escape reports whether the player wants to go back.
func (s *shell) escape() bool {
	return s.focus == "" && s.binding == "" && s.in.pressed(ebiten.KeyEscape)
}

func (s *shell) dim(alpha uint8) {
	s.draw(func(dst *ebiten.Image) { fillRect(dst, rect{0, 0, s.width, s.height}, color.NRGBA{6, 10, 8, alpha}) })
}

const (
	headHeight = 60
	margin     = 24
)

// head draws the title of a page with a button to go back. It returns the
// place for the page and whether to leave it.
func (s *shell) head(title string) (area rect, leave bool) {
	s.dim(205)
	leave = s.bigButton(rect{margin, 14, 120, 34}, s.tr("Back"), false, "Esc")
	s.title(margin+140, 22, title, alignLeft)
	return rect{margin, headHeight, s.width - 2*margin, s.height - headHeight - margin}, leave || s.escape()
}

func (s *shell) title(x, y float32, text string, a align) {
	s.draw(func(dst *ebiten.Image) {
		drawText(dst, s.sprites.get("font_default"), text, x, y, a, tint{0.7, 1, 0.7, 1})
	})
}

// caption is a small title of a group.
func (s *shell) caption(x, y float32, text string) {
	s.label(x, y, text, alignLeft, tint{0.5, 0.95, 1, 1})
}

// tank draws a tank with a skin.
func (s *shell) tank(skin string, x, y, size float32, dir sim.Vec2) {
	s.draw(func(dst *ebiten.Image) {
		sp := s.sprites.get("skin/" + skin)
		c := &canvas{dst: dst, sprites: s.sprites}
		c.sized(sp, 0, opaque, sim.Vec2{X: x, Y: y}, dir, size, size)
	})
}

// mapPicture fits the picture of a map into the place.
func (s *shell) mapPicture(name string, r rect, tone tint) {
	img := s.preview(name)
	s.draw(func(dst *ebiten.Image) {
		fillRect(dst, r, uiField)
		if img == nil {
			return
		}
		size := img.Bounds().Size()
		k := min(r.w/float32(size.X), r.h/float32(size.Y))
		op := &ebiten.DrawImageOptions{Filter: ebiten.FilterLinear}
		op.GeoM.Scale(float64(k), float64(k))
		op.GeoM.Translate(float64(r.x+(r.w-float32(size.X)*k)/2), float64(r.y+(r.h-float32(size.Y)*k)/2))
		op.ColorScale.Scale(tone.r, tone.g, tone.b, tone.a)
		dst.DrawImage(img, op)
	})
}

func (s *shell) stars(x, y float32, n int) {
	s.draw(func(dst *ebiten.Image) {
		c := &canvas{dst: dst, sprites: s.sprites}
		sp := s.sprites.get("ui/star")
		for i := range 3 {
			tone := tint{0.15, 0.17, 0.15, 0.8}
			if i < n {
				tone = tint{1, 0.85, 0.2, 1}
			}
			c.sized(sp, 0, tone, sim.Vec2{X: x + float32(i)*20, Y: y}, sim.Vec2{X: 1}, 18, 18)
		}
	})
}
