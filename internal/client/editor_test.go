package client

import (
	"fmt"
	"io/fs"
	"math"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/hajimehoshi/ebiten/v2"

	"tzod/internal/mapfile"
	"tzod/internal/sim"
)

// hand works with the editor like a player does, without a window.
type hand struct {
	t      *testing.T
	e      *editor
	x, y   float32
	keys   []ebiten.Key // are held
	screen *ebiten.Image
}

func (h *hand) tick(in input, pressed ...ebiten.Key) {
	in.x, in.y = h.x, h.y
	in.held = func(k ebiten.Key) bool { return slices.Contains(h.keys, k) }
	in.pressed = func(k ebiten.Key) bool { return slices.Contains(pressed, k) }
	h.e.update(in, 1024, viewHeight)
	h.e.drawTo(h.screen)
}

func (h *hand) moveTo(p sim.Vec2) {
	q := h.e.toScreen(p)
	h.x, h.y = q.X, q.Y
}

func (h *hand) drag(button func(*input, mouseButton), way ...sim.Vec2) {
	for i, p := range way {
		h.moveTo(p)
		var in input
		button(&in, mouseButton{down: true, pressed: i == 0})
		h.tick(in)
	}
	var in input
	button(&in, mouseButton{released: true})
	h.tick(in)
	h.tick(input{})
}

func leftButton(in *input, b mouseButton)  { in.left = b }
func rightButton(in *input, b mouseButton) { in.right = b }

func (h *hand) press(keys ...ebiten.Key) { h.tick(input{}, keys...) }

func (h *hand) write(text string) { h.tick(input{typed: []rune(text)}) }

func (h *hand) is(p sim.Vec2, want string) {
	h.t.Helper()
	got := ""
	if i := h.e.doc.find(p); i >= 0 {
		got = h.e.doc.objects[i].Class()
	}
	if got != want {
		h.t.Errorf("at %v there is %q, want %q", p, got, want)
	}
}

func newHand(t *testing.T) (*hand, *app) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", home)
	t.Setenv("AppData", home)
	a := &app{assets: silent(), set: defaultSettings(), size: [2]int{1024, viewHeight}}
	a.assets.user = userFiles()
	a.assets.sprites = must(loadSprites(testData))
	if err := a.assets.findMaps(); err != nil {
		t.Fatal(err)
	}
	a.openEditor()
	h := &hand{t: t, e: a.editor, screen: ebiten.NewImage(1024, viewHeight)}
	h.tick(input{})
	return h, a
}

func at2(x, y float32) sim.Vec2 { return sim.Vec2{X: x * block, Y: y * block} }

func TestEditorMouse(t *testing.T) {
	h, _ := newHand(t)
	e := h.e
	if e.doc.changed() {
		t.Error("a new map is already changed")
	}
	// A fast stroke has no gaps.
	h.drag(leftButton, at2(3.5, 5.5), at2(12.5, 5.5))
	for x := float32(3.5); x < 13; x++ {
		h.is(at2(x, 5.5), "wall_concrete")
	}
	h.press(ebiten.KeyZ) // without Ctrl it does nothing
	h.keys = []ebiten.Key{ebiten.KeyControl}
	h.press(ebiten.KeyZ)
	h.is(at2(8.5, 5.5), "")
	h.press(ebiten.KeyY)
	h.is(at2(8.5, 5.5), "wall_concrete")
	h.keys = nil

	// A click turns, and the next walls have the same shape.
	h.drag(leftButton, at2(8.5, 5.5))
	h.drag(leftButton, at2(8.5, 8.5))
	for _, y := range []float32{5.5, 8.5} {
		if c := e.doc.objects[e.doc.find(at2(8.5, y))].Int("corner", 0); c != 1 {
			t.Errorf("the shape at %v is %d", y, c)
		}
	}
	h.drag(rightButton, at2(3.5, 5.5), at2(6.5, 5.5))
	h.is(at2(5.5, 5.5), "")
	h.is(at2(7.5, 5.5), "wall_concrete")

	h.keys = []ebiten.Key{ebiten.KeyShift}
	e.class = classOf("water")
	h.drag(leftButton, at2(15.5, 10.5), at2(20.5, 13.5))
	h.keys = nil
	if n := countOf(e.doc, "water"); n != 24 {
		t.Errorf("%d blocks of water, want 24", n)
	}

	// Move an object, then delete it.
	e.class = classOf("weap_bfg")
	h.drag(leftButton, at2(5, 15))
	h.press(ebiten.KeyV)
	h.drag(leftButton, at2(5, 15), at2(6, 15), at2(9, 16))
	h.is(at2(9, 16), "weap_bfg")
	h.is(at2(5, 15), "")
	h.press(ebiten.KeyDelete)
	h.is(at2(9, 16), "")
	h.keys = []ebiten.Key{ebiten.KeyControl}
	h.press(ebiten.KeyZ)
	h.press(ebiten.KeyZ)
	h.keys = nil
	h.is(at2(5, 15), "weap_bfg") // the whole way is one step

	// A brush from an object keeps its properties.
	h.keys = []ebiten.Key{ebiten.KeyAlt}
	h.drag(leftButton, at2(8.5, 5.5))
	h.keys = nil
	if e.tool != toolBrush || e.class.name != "wall_concrete" || e.brush().Int("corner", 0) != 1 {
		t.Errorf("the brush is %s", e.class.name)
	}
	// Clicks in one place go through everything that is there.
	p := at2(25.5, 15.5)
	for _, class := range []string{"wall_brick", "wood"} {
		e.doc.place(classOf(class).brush(), p)
	}
	h.press(ebiten.KeyV)
	for _, want := range []string{"wood", "wall_brick", "wood"} {
		h.drag(leftButton, p)
		if got := e.doc.objects[e.chosen].Class(); got != want {
			t.Errorf("chosen %s, want %s", got, want)
		}
	}
	h.drag(leftButton, p) // the wall again
	h.drag(leftButton, p, at2(26, 16), at2(27.5, 17.5))
	h.is(p, "wood")
	h.is(at2(27.5, 17.5), "wall_brick")

	// Clicks on panels do not paint.
	before := len(e.doc.undo)
	h.x, h.y = 900, 700
	h.tick(input{left: mouseButton{down: true, pressed: true}})
	h.tick(input{left: mouseButton{released: true}})
	if len(e.doc.undo) != before {
		t.Error("a click on the panel changes the map")
	}
	// The point under the mouse stays when the scale changes.
	h.moveTo(at2(10, 10))
	p = e.toWorld(h.x, h.y)
	h.tick(input{wheelY: 1})
	if e.toWorld(h.x, h.y).Sub(p).Len() > 0.1 {
		t.Error("the map jumps when the scale changes")
	}
}

func TestEditorSavesAndPlays(t *testing.T) {
	h, a := newHand(t)
	e := h.e
	ctrl := func(k ebiten.Key) {
		h.keys = []ebiten.Key{ebiten.KeyControl}
		h.press(k)
		h.keys = nil
	}
	// A map without respawn points is not played.
	h.press(ebiten.KeyF5)
	if a.link != nil || !e.bad {
		t.Error("a map without respawn points is started")
	}
	e.class = classOf("respawn_point")
	h.drag(leftButton, at2(10, 10))

	// Names of the game are not taken.
	ctrl(ebiten.KeyS)
	h.write("dm2")
	h.press(ebiten.KeyEnter)
	if e.name != "" || e.dialog == nil {
		t.Fatalf("saved as %q", e.name)
	}
	h.write(" мой")
	h.press(ebiten.KeyEnter)
	if e.name != "dm2 мой" || e.dialog != nil || e.doc.changed() || !slices.Contains(a.assets.maps, "dm2 мой") {
		t.Fatalf("name %q, changed %v, message %q", e.name, e.doc.changed(), e.message)
	}
	if slices.ContainsFunc(must(fs.ReadDir(a.assets.user, "maps")), func(d fs.DirEntry) bool { return strings.HasSuffix(d.Name(), ".tmp") }) {
		t.Error("a temporary file is left")
	}

	// Change it, save it again and open it.
	h.drag(leftButton, at2(14, 10))
	ctrl(ebiten.KeyS)
	ctrl(ebiten.KeyO)
	if err := e.open("dm2 мой"); err != nil {
		t.Fatal(err)
	}
	if n := countOf(e.doc, "respawn_point"); n != 2 {
		t.Errorf("%d respawn points in the file", n)
	}

	// Leaving with changes asks first.
	h.drag(leftButton, at2(18, 10))
	h.press(ebiten.KeyEscape) // to the selection
	h.press(ebiten.KeyEscape)
	if a.editor == nil || e.dialog == nil {
		t.Fatal("changes are lost")
	}
	h.press(ebiten.KeyEscape)
	if e.dialog != nil {
		t.Fatal("the window is not closed")
	}

	// Play what is on the screen, not in the file.
	h.press(ebiten.KeyF5)
	if a.link == nil {
		t.Fatalf("not started: %s", e.message)
	}
	defer func() {
		if a.link != nil {
			a.link.cancel()
		}
	}()
	for start := time.Now(); a.game == nil || !a.game.alive; time.Sleep(5 * time.Millisecond) {
		a.receive()
		if a.link == nil || time.Since(start) > 10*time.Second {
			t.Fatalf("no game, notice %q, message %q", a.notice, e.message)
		}
		if a.game != nil {
			a.game.control(sim.Control{})
			a.game.step()
		}
	}
	if a.editing() || a.game.welcome.Map != "dm2 мой" {
		t.Errorf("playing %q", a.game.welcome.Map)
	}
	a.leave("")
	if !a.editing() || countOf(e.doc, "respawn_point") != 3 || !e.doc.changed() {
		t.Error("the editor is not as it was")
	}
}

func must[T any](x T, err error) T {
	if err != nil {
		panic(err)
	}
	return x
}

// TestStockMapsAreCopied opens a map of the game and one with the same name on
// a server.
func TestStockMapsAreCopied(t *testing.T) {
	h, a := newHand(t)
	if err := h.e.open("dm2"); err != nil {
		t.Fatal(err)
	}
	if h.e.name != "" || h.e.form.name != "dm2 2" {
		t.Errorf("name %q, offered %q", h.e.name, h.e.form.name)
	}
	for name, ok := range map[string]bool{"a": true, "dm2": false, "../x": false, "a/b": false, "": false, " a": false, "Карта 1": true, ".x": false, "a\nb": false} {
		if err := a.assets.checkMapName(name); (err == nil) != ok {
			t.Errorf("%q: %v", name, err)
		}
	}
	for _, name := range a.assets.maps {
		data, err := a.assets.readMap(name)
		if err != nil {
			t.Fatal(err)
		}
		if err := h.e.open(name); err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		out, err := h.e.doc.file().Encode()
		if err != nil || string(out) != string(data) {
			t.Errorf("%s changes when it is opened, %v", name, err)
		}
	}
}

func TestBrokenOwnMapIsLeftOut(t *testing.T) {
	_, a := newHand(t)
	good := must(classOfMap(true).Encode())
	bad := must(classOfMap(false).Encode())
	for name, data := range map[string][]byte{"good": good, "bad": bad, "worse": []byte("not a map")} {
		if err := writeMap(name, data); err != nil {
			t.Fatal(err)
		}
	}
	if err := a.assets.findMaps(); err != nil {
		t.Fatal(err)
	}
	list, err := a.assets.mapRotation("good")
	if err != nil || list[0].Name != "good" || len(list) != 71 {
		t.Errorf("%d maps, %v", len(list), err)
	}
	if _, err := a.assets.mapRotation("bad"); err == nil {
		t.Error("a map without respawn points is started")
	}
}

func classOfMap(points bool) *mapfile.Map {
	d := newDoc(emptyMap(20, 20, true))
	if points {
		d.place(classOf("respawn_point").brush(), at2(5, 5))
	}
	return d.file()
}

func TestTextsOfOldMaps(t *testing.T) {
	const text = "Привет, ёж!"
	if got := fromFile(toFile(text)); got != text || len(toFile(text)) != 11 {
		t.Errorf("got %q", got)
	}
}

func TestNumbersAreTyped(t *testing.T) {
	h, _ := newHand(t)
	e := h.e
	click := func(x, y float32) {
		h.x, h.y = x, y
		h.tick(input{left: mouseButton{down: true, pressed: true}})
		h.tick(input{left: mouseButton{released: true}})
	}
	size := func(want int, what string) {
		t.Helper()
		if e.form.width != want {
			t.Errorf("%s: width %d, want %d", what, e.form.width, want)
		}
	}
	e.showNew()
	h.tick(input{})
	// The window is 340 by 230, the row is the first one in it.
	x, y := float32((1024-340)/2+16+150+70), float32((viewHeight-230)/2+36+12)
	click(x, y)
	h.write("6")
	size(8, "below the least")
	h.write("4x")
	size(64, "typed")
	h.press(ebiten.KeyBackspace)
	h.write("000")
	size(256, "above the most")
	h.press(ebiten.KeyEnter)
	if e.dialog == nil || e.focus != "" {
		t.Error("Enter closes the window instead of the field")
	}
	click(x, y)
	h.write("40")
	click(x+60, y) // the button of the stepper
	size(41, "plus after typing")
	click(x, y)
	h.write("50")
	click(float32((1024+340)/2-16-120-8-60), float32((viewHeight+230)/2-16-14)) // Create
	if e.dialog != nil || e.doc.number("width") != 50 {
		t.Errorf("the width of the map is %d, want 50", e.doc.number("width"))
	}

	// A property of an object, all digits are one step.
	i := e.doc.place(classOf("pu_health").brush(), at2(10, 10))
	h.tick(input{})
	e.tool, e.chosen = toolSelect, i
	h.tick(input{})
	steps := len(e.doc.undo)
	for y := float32(320); y < 400 && e.focus == ""; y += 4 {
		click(1024-60, y)
	}
	h.write("4")
	h.write("5")
	h.press(ebiten.KeyEnter)
	if got := e.doc.objects[i].Float("respawn_time", 0); got != 45 || len(e.doc.undo) != steps+1 {
		t.Errorf("comes back in %v, %d steps", got, len(e.doc.undo)-steps)
	}
}

func TestDirectionIsTyped(t *testing.T) {
	h, _ := newHand(t)
	e := h.e
	i := e.doc.place(classOf("turret_cannon").brush(), at2(10, 10))
	e.tool, e.chosen = toolSelect, i
	h.tick(input{})
	id := fmt.Sprint(i, "turret_cannon", "dir")
	for y := float32(320); y < 460 && e.focus != id; y += 4 {
		h.x, h.y = 1024-60, y
		h.tick(input{left: mouseButton{down: true, pressed: true}})
		h.tick(input{left: mouseButton{released: true}})
	}
	for _, digit := range "100" {
		h.write(string(digit))
	}
	if got := e.doc.objects[i].Float("dir", 0); math.Abs(float64(got)-100*math.Pi/180) > 1e-5 {
		t.Errorf("the direction is %v", got)
	}
	h.x = 1024 - 18 // plus
	h.tick(input{left: mouseButton{down: true, pressed: true}})
	if got := e.doc.objects[i].Float("dir", 0); math.Abs(float64(got)-112.5*math.Pi/180) > 1e-5 {
		t.Errorf("the next direction is %v", got*180/math.Pi)
	}
}

func TestMenuNumbersAreTyped(t *testing.T) {
	bots, sound, calls := 3, 80, 0
	m := &menu{rows: []row{
		{label: "Bots", number: &bots, hi: 15},
		{label: "Sound", number: &sound, hi: 100, after: func() { calls++ }},
	}}
	m.typeNumber(nil, false)
	if bots != 3 || m.typing != 0 {
		t.Error("the number changes by itself")
	}
	for _, c := range []struct {
		typed     string
		backspace bool
		want      int
	}{{"1", false, 1}, {"2", false, 12}, {"0", false, 15}, {"", true, 12}, {"x", false, 12}, {"", true, 1}, {"", true, 0}, {"7", false, 7}} {
		if m.typeNumber([]rune(c.typed), c.backspace); bots != c.want {
			t.Errorf("after %q the number is %d, want %d", c.typed, bots, c.want)
		}
	}
	m.chosen = 1
	m.typeNumber(nil, true)
	if sound != 8 || calls != 1 {
		t.Errorf("sound %d, %d calls", sound, calls)
	}
	m.chosen = 0
	m.typeNumber([]rune("5"), false)
	if bots != 5 {
		t.Errorf("a new number begins with the old one: %d", bots)
	}
}

// TestAllNumbersCanBeTyped looks at the menus of the game.
func TestAllNumbersCanBeTyped(t *testing.T) {
	_, a := newHand(t)
	for _, m := range []*menu{a.gameMenu(false), a.gameMenu(true), a.settingsMenu(a.mainMenu)} {
		for _, r := range m.rows {
			if r.value == nil || r.number != nil {
				continue
			}
			if v := strings.TrimSuffix(r.value(), "%"); v != "" && strings.Trim(v, "0123456789") == "" {
				t.Errorf("%s cannot be typed", r.label)
			}
		}
	}
}
