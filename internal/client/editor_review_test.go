package client

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hajimehoshi/ebiten/v2"

	"tzod/internal/mapfile"
	"tzod/internal/sim"
)

// TestChangesWhileDragging changes the map by keys while the button is held.
func TestChangesWhileDragging(t *testing.T) {
	for name, keys := range map[string][]ebiten.Key{
		"delete": {ebiten.KeyDelete}, "escape": {ebiten.KeyEscape},
		"undo": {ebiten.KeyControl, ebiten.KeyZ}, "redo": {ebiten.KeyControl, ebiten.KeyY},
		"help": {ebiten.KeyF1}, "open": {ebiten.KeyControl, ebiten.KeyO},
	} {
		h, _ := newHand(t)
		e := h.e
		e.class = classOf("crate")
		h.drag(leftButton, at2(5, 5))
		e.tool = toolSelect
		held := mouseButton{down: true}
		h.moveTo(at2(5, 5))
		h.tick(input{left: mouseButton{down: true, pressed: true}})
		h.moveTo(at2(8, 8))
		h.tick(input{left: held})
		if e.drag != dragMove || e.chosen < 0 {
			t.Fatalf("%s: nothing is dragged", name)
		}
		if len(keys) > 1 {
			h.keys = keys[:1]
		}
		h.tick(input{left: held}, keys[len(keys)-1])
		h.keys = nil
		h.moveTo(at2(12, 12))
		h.tick(input{left: held})
		if e.dialog != nil {
			h.press(ebiten.KeyEscape)
			h.press(ebiten.KeyEscape)
			h.moveTo(at2(14, 14))
			h.tick(input{})
		}
		h.tick(input{left: mouseButton{released: true}})
		h.is(at2(12, 12), "")
		h.is(at2(14, 14), "")
		if e.drag != dragNone {
			t.Errorf("%s: still dragging", name)
		}
	}
}

// TestRejectedDraftIsForgotten plays a changed map and does not save it.
func TestRejectedDraftIsForgotten(t *testing.T) {
	h, a := newHand(t)
	saved := must(classOfMap(true).Encode())
	if err := writeMap("mine", saved); err != nil {
		t.Fatal(err)
	}
	if err := a.assets.findMaps(); err != nil {
		t.Fatal(err)
	}
	if err := h.e.open("mine"); err != nil {
		t.Fatal(err)
	}
	h.e.class = classOf("crate")
	h.drag(leftButton, at2(10, 10))
	h.press(ebiten.KeyF5)
	if a.link == nil || string(must(a.assets.readMap("mine"))) == string(saved) {
		t.Fatal("the changed map is not played")
	}
	a.leave("")
	if string(must(a.assets.readMap("mine"))) != string(saved) {
		t.Error("the draft is used after the game")
	}
	if err := h.e.open("mine"); err != nil {
		t.Fatal(err)
	}
	h.is(at2(10, 10), "")
}

func TestSimilarNamesAreNoticed(t *testing.T) {
	_, a := newHand(t)
	if err := writeMap("Arena", must(classOfMap(true).Encode())); err != nil {
		t.Fatal(err)
	}
	// What the file system itself thinks about the case of letters.
	probe := filepath.Join(t.TempDir(), "X")
	if err := os.WriteFile(probe, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := os.Stat(filepath.Join(filepath.Dir(probe), "x"))
	for name, want := range map[string]bool{"Arena": true, "arena": err == nil, "other": false} {
		if got := a.assets.hasOwn(name); got != want {
			t.Errorf("%s: %v, want %v", name, got, want)
		}
	}
}

// TestSaveOverSimilarName types a name that differs by the case only.
func TestSaveOverSimilarName(t *testing.T) {
	h, a := newHand(t)
	old := must(classOfMap(true).Encode())
	if err := writeMap("Arena", old); err != nil {
		t.Fatal(err)
	}
	if !a.assets.hasOwn("arena") {
		t.Skip("the names are different here")
	}
	h.e.save(nil)
	h.write("arena")
	h.press(ebiten.KeyEnter)
	if h.e.dialog == nil || string(must(fs.ReadFile(a.assets.user, mapPath("Arena")))) != string(old) {
		t.Error("a map is replaced without a question")
	}
}

func TestLargestMapsCanBeSent(t *testing.T) {
	m := emptyMap(256, 256, false)
	for _, class := range []string{"wall_brick", "wood"} {
		b := classOf(class).brush()
		for i := range 256 * 256 {
			m.Objects = append(m.Objects, at(b, sim.Vec2{X: float32(i%256)*block + 16, Y: float32(i/256)*block + 16}))
		}
	}
	data := must(m.Encode())
	packed, err := mapfile.Pack(data)
	if err != nil {
		t.Fatalf("%d bytes: %v", len(data), err)
	}
	t.Logf("%d bytes, %d packed", len(data), len(packed))
}

// TestMapsThatCannotBeSent plays them alone, but not on a server.
func TestMapsThatCannotBeSent(t *testing.T) {
	h, a := newHand(t)
	m := classOfMap(true)
	for range 100 {
		m.Objects = append(m.Objects, at(classOf("wood").brush(), at2(5.5, 7.5)))
	}
	if err := writeMap("pile", must(m.Encode())); err != nil {
		t.Fatal(err)
	}
	if err := a.assets.findMaps(); err != nil {
		t.Fatal(err)
	}
	if _, err := a.assets.mapRotation("pile", false); err != nil {
		t.Error(err)
	}
	if _, err := a.assets.mapRotation("pile", true); err == nil {
		t.Error("a map that cannot be sent is chosen for a server")
	}
	list, err := a.assets.mapRotation("dm2", true)
	for _, f := range list {
		if err != nil || f.Name == "pile" {
			t.Error("a map that cannot be sent is in the list of a server")
		}
	}
	if err := h.e.open("pile"); err != nil {
		t.Fatal(err)
	}
	h.e.save(nil)
	if !h.e.bad || !strings.Contains(h.e.message, "Only for this computer") {
		t.Errorf("message %q", h.e.message)
	}
}
