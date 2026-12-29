package client

import (
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"

	"github.com/hajimehoshi/ebiten/v2"

	"tzod/internal/mapfile"
	"tzod/internal/sim"
)

// Panels of the editor.

func (e *editor) toolbar() {
	e.panel(rect{0, 0, e.width, editorTop})
	x := float32(6)
	add := func(text string, on bool, tip string) bool {
		w := textWidth(e.font(), text) + 16
		r := rect{x, 6, w, editorTop - 12}
		x += w + 4
		return e.button(r, text, on, tip)
	}
	gap := func() { x += 8 }

	if add(e.tr("Menu"), false, e.tr("Back to the main menu")) {
		e.leave(e.quit)
	}
	gap()
	if add(e.tr("New"), false, "Ctrl+N") {
		e.leave(e.showNew)
	}
	if add(e.tr("Open"), false, "Ctrl+O") {
		e.leave(e.showOpen)
	}
	if add(e.tr("Save"), false, "Ctrl+S") {
		e.save(nil)
	}
	if add(e.tr("Save as"), false, "") {
		e.form.name = e.name
		if e.name != "" {
			e.form.name = e.freeName(e.name)
		}
		e.form.then, e.dialog, e.focus = nil, e.saveWindow, "name"
	}
	if add(e.tr("Map"), false, e.tr("Size, author and script of the map")) {
		e.form.attrs = maps.Clone(e.doc.attrs)
		e.form.width, e.form.height = e.doc.number("width"), e.doc.number("height")
		e.dialog = e.mapWindow
	}
	gap()
	if add(e.tr("Undo"), false, "Ctrl+Z") {
		e.undoStep()
	}
	if add(e.tr("Redo"), false, "Ctrl+Y") {
		e.redoStep()
	}
	gap()
	if add(e.tr("Try it"), false, e.tr("Play this map now (F5)")) {
		e.try()
	}
	gap()
	if add("-", false, e.tr("Smaller")) {
		e.zoomAtCenter(-1)
	}
	if add(fmt.Sprintf("%.0f%%", e.scale()*100), false, e.tr("Show the whole map (F)")) {
		e.showAll()
	}
	if add("+", false, e.tr("Larger")) {
		e.zoomAtCenter(1)
	}
	if add(e.tr("Grid"), e.grid, "G") {
		e.grid = !e.grid
	}
	if add("?", false, e.tr("Help (F1)")) {
		e.dialog = e.helpWindow
	}
}

func (e *editor) zoomAtCenter(k int) { e.zoom = max(0, min(len(zooms)-1, e.zoom+k)) }

func (e *editor) sidebar() {
	side := rect{e.width - editorSide, editorTop, editorSide, e.height - editorTop}
	e.panel(side)
	x, y := side.x+8, side.y+8
	const half = (editorSide - 16 - 4) / 2
	if e.button(rect{x, y, half, 24}, e.tr("Select"), e.tool == toolSelect, e.tr("Select and move objects (V)")) {
		e.tool = toolSelect
	}
	if e.button(rect{x + half + 4, y, half, 24}, e.tr("Erase"), e.tool == toolErase, e.tr("Erase objects (X), or use the right button")) {
		e.tool, e.chosen = toolErase, -1
	}
	y += 32

	const cell, cols = 38, 5
	for i := range mapClasses {
		c := &mapClasses[i]
		if i == 9 || i == 13 {
			y += 4 // groups: ground, turrets, items
		}
		col := i % cols
		switch {
		case i >= 13:
			col = (i - 13) % cols
		case i >= 9:
			col = i - 9
		}
		if col == 0 && i > 0 {
			y += cell + 1
		}
		o := c.brush()
		if b, ok := e.brushes[c.name]; ok {
			o = b
		}
		r := rect{x + float32(col)*(cell+1), y, cell, cell}
		if e.picturePress(r, e.tool == toolBrush && e.class == c, e.tr(c.label), func(dst *ebiten.Image, r rect) {
			e.drawIcon(dst, o, r.shrink(4), 1)
		}) {
			e.class, e.tool, e.chosen = c, toolBrush, -1
		}
	}
	y += cell + 10
	e.properties(x, y, editorSide-16)
}

// properties shows what can be changed in the chosen object or in the brush.
func (e *editor) properties(x, y, w float32) {
	c, o := e.class, mapfile.Object{}
	switch {
	case e.chosen >= 0 && e.doc.objects[e.chosen] != nil:
		o = *e.doc.objects[e.chosen]
		if c = classOf(o.Class()); c == nil {
			e.label(x, y, o.Class(), alignLeft, opaque)
			return
		}
		e.label(x, y, e.tr(c.label), alignLeft, tint{0.5, 0.95, 1, 1})
	case e.tool == toolBrush:
		o = e.brush()
		e.label(x, y, e.tr(c.label), alignLeft, tint{0.7, 1, 0.7, 1})
	default:
		e.label(x, y, e.tr("Click an object to see it"), alignLeft, fade(0.6))
		return
	}
	y += 18
	set := func(name string, v mapfile.Value) {
		o = o.With(name, v)
		if e.chosen >= 0 {
			e.doc.set(e.chosen, &o)
		} else {
			e.brushes[c.name] = o
		}
	}
	const row = 24
	for _, p := range c.props {
		if p.kind == propText && e.chosen < 0 && p.name != "texture" {
			continue // names and scripts are only for certain objects
		}
		if y+row > e.height-editorBottom {
			return
		}
		value, right := p.get(o), rect{x + 92, y, w - 92, row - 4}
		if p.kind == propText {
			right = rect{x + 70, y, w - 70, row - 4}
		}
		if p.kind != propCorner {
			e.label(x, y+4, e.fit(e.tr(p.label), right.x-x), alignLeft, fade(0.8))
		}
		switch p.kind {
		case propCorner:
			kind, now := sim.KindByClass(c.name), max(0, int(value))%5
			for i := range 5 {
				if e.picturePress(rect{x + float32(i)*39, y, 38, 38}, i == now, "", func(dst *ebiten.Image, r rect) {
					s := e.sprites.get(wallSprite(kind, i))
					cv := &canvas{dst: dst, sprites: e.sprites}
					cv.sized(s, 0, opaque, sim.Vec2{X: r.x + r.w/2, Y: r.y + r.h/2}, sim.Vec2{X: 1}, 28, 28)
				}) {
					set(p.name, mapfile.Int(i))
				}
			}
			y += 20
		case propAngle:
			step := 2 * math.Pi / float64(max(4, c.turn))
			turns := math.Round(float64(value) / step)
			degrees := (int(math.Round(float64(value)*180/math.Pi))%360 + 360) % 360
			typed, k := e.typedStepper(fmt.Sprint(e.chosen, c.name, p.name), right, &degrees, 0, 359, fmt.Sprint(degrees))
			switch {
			case typed:
				set(p.name, mapfile.Float(float32(float64(degrees)*math.Pi/180)))
			case k != 0:
				e.focus = ""
				set(p.name, mapfile.Float(float32(math.Mod(turns+float64(k)+float64(10*c.turn), float64(max(4, c.turn)))*step)))
			}
		case propBool:
			if e.button(right, e.tr(yesNo(value != 0)), value != 0, "") {
				set(p.name, mapfile.Int(1-min(1, max(0, int(value)))))
			}
		case propInt, propFloat:
			n := int(value / p.step) // what is seen is in steps
			shown := fmt.Sprint(n)
			if p.name == "team" && n == 0 {
				shown = e.tr("none")
			}
			if e.number(fmt.Sprint(e.chosen, c.name, p.name), right, &n, int(p.lo/p.step), int(p.hi/p.step), shown) {
				set(p.name, p.value(float32(n)*p.step))
			}
		case propText:
			text := fromFile(o.String(p.name))
			if e.field(fmt.Sprint(e.chosen, p.name), right, &text, 1000) {
				set(p.name, mapfile.Text(toFile(text)))
			}
		}
		y += row
	}
	if e.chosen < 0 {
		return
	}
	y += 4
	if y+row > e.height-editorBottom {
		return
	}
	if e.button(rect{x, y, w/2 - 2, row}, e.tr("Take as a brush"), false, e.tr("Paint objects like this one (Alt and a click)")) {
		e.pick(e.chosen)
	} else if e.button(rect{x + w/2 + 2, y, w/2 - 2, row}, e.tr("Delete"), false, "Delete") {
		e.doc.set(e.chosen, nil)
		e.chosen = -1
	}
}

func (e *editor) status() {
	r := rect{0, e.height - editorBottom, e.width - editorSide, editorBottom}
	e.panel(r)
	y := r.y + (r.h-e.font().height)/2
	name := e.name
	if name == "" {
		name = e.tr("new map")
	}
	if e.doc.changed() {
		name += " *"
	}
	e.label(r.w-8, y, name, alignRight, tint{0.7, 1, 0.7, 1})
	switch {
	case e.fresh > 0 && e.bad:
		e.label(8, y, e.message, alignLeft, tint{1, 0.55, 0.4, 1})
	case e.fresh > 0:
		e.label(8, y, e.message, alignLeft, tint{1, 0.9, 0.5, 1})
	default:
		hint := e.tr("Left button: select and move.  Right button: erase.  Wheel: zoom.  WASD: move the view")
		switch {
		case e.tool == toolErase:
			hint = e.tr("Left button: erase.  Wheel: zoom.  WASD: move the view")
		case e.tool == toolBrush && e.class.layer == layerSolid && e.class.size == block:
			hint = e.tr("Left button: paint, again: turn.  Shift: fill.  Right button: erase.  Alt: take as a brush")
		case e.tool == toolBrush:
			hint = e.tr("Left button: put, again: turn.  Right button: erase.  Alt: take as a brush")
		}
		e.label(8, y, hint, alignLeft, fade(0.65))
	}
}

// Windows.

// answers draws buttons at the bottom of a window and returns the pressed one.
func (e *editor) answers(r rect, list ...string) int {
	const w, h = 120, 28
	x := r.x + r.w - float32(len(list))*(w+8) + 8
	for i, text := range list {
		if e.button(rect{x + float32(i)*(w+8), r.y + r.h - h, w, h}, text, i == 0, "") {
			return i
		}
	}
	return -1
}

func (e *editor) showNew() {
	e.form.width, e.form.height, e.form.border = 32, 24, true
	e.dialog = e.newWindow
}

func (e *editor) sizeRows(r rect, y *float32) {
	const most = 256
	for _, side := range []struct {
		label string
		value *int
	}{{label: "Width, blocks", value: &e.form.width}, {label: "Height, blocks", value: &e.form.height}} {
		e.label(r.x, *y+5, e.tr(side.label), alignLeft, opaque)
		e.number(side.label, rect{r.x + 150, *y, 140, 24}, side.value, 8, most, fmt.Sprint(*side.value))
		*y += 32
	}
	e.label(r.x, *y, e.tr("Click a number to type it. Shift: by ten"), alignLeft, fade(0.6))
	*y += 24
}

func (e *editor) newWindow() {
	r := e.window(e.width, e.height, 340, 230, e.tr("New map"))
	y := r.y
	e.sizeRows(r, &y)
	e.label(r.x, y+5, e.tr("Concrete around"), alignLeft, opaque)
	if e.button(rect{r.x + 150, y, 140, 24}, e.tr(yesNo(e.form.border)), e.form.border, "") {
		e.form.border = !e.form.border
	}
	switch e.answers(r, e.tr("Create"), e.tr("Cancel")) {
	case 0:
		e.load("", emptyMap(e.form.width, e.form.height, e.form.border))
		e.form.name = ""
	case 1:
		e.dialog = nil
	}
}

func (e *editor) showOpen() {
	e.form.filter, e.form.scroll = "", 0
	e.dialog, e.focus = e.openWindow, "filter"
}

func (e *editor) openWindow() {
	const cols, rows, h = 3, 16, 26
	r := e.window(e.width, e.height, min(e.width-40, 760), 580, e.tr("Open a map"))
	e.label(r.x, r.y+5, e.tr("Search"), alignLeft, opaque)
	if e.field("filter", rect{r.x + 70, r.y, 240, 24}, &e.form.filter, 40) {
		e.form.scroll = 0
	}
	e.label(r.x+r.w, r.y+5, e.tr("Your maps are marked with a star"), alignRight, fade(0.6))
	var found []string
	for _, name := range e.maps {
		if strings.Contains(strings.ToLower(name), strings.ToLower(e.form.filter)) {
			found = append(found, name)
		}
	}
	lines := (len(found) + cols - 1) / cols
	area := rect{r.x, r.y + 34, r.w, rows * h}
	e.scrolled(area, &e.form.scroll, lines, rows)
	w := (r.w - 4*(cols-1)) / cols
	for i, name := range found {
		line := i/cols - e.form.scroll
		if line < 0 || line >= rows {
			continue
		}
		text := name
		if slices.Contains(e.ownMaps, name) {
			text = "* " + name
		}
		if e.button(rect{r.x + float32(i%cols)*(w+4), area.y + float32(line)*h, w, h - 4}, text, name == e.name, "") {
			if err := e.open(name); err != nil {
				e.warn(e.trf("Error: %s", err))
			}
			e.dialog = nil
			return
		}
	}
	if lines > rows {
		e.label(r.x, r.y+r.h-20, e.tr("Turn the wheel to see more"), alignLeft, fade(0.6))
	}
	if e.answers(r, e.tr("Cancel")) == 0 {
		e.dialog = nil
	}
}

func (e *editor) saveWindow() {
	r := e.window(e.width, e.height, 420, 170, e.tr("Save the map"))
	e.label(r.x, r.y+5, e.tr("Name"), alignLeft, opaque)
	enter := e.focus == "name" && e.in.pressed(ebiten.KeyEnter)
	e.field("name", rect{r.x + 70, r.y, r.w - 70, 24}, &e.form.name, 40)
	err := e.checkMapName(e.form.name)
	exists := slices.Contains(e.ownMaps, e.form.name) && e.form.name != e.name
	switch {
	case err != nil && e.form.name != "":
		e.label(r.x, r.y+36, e.tr(err.Error()), alignLeft, tint{1, 0.55, 0.4, 1})
	case exists:
		e.label(r.x, r.y+36, e.tr("You have such a map, it will be replaced"), alignLeft, tint{1, 0.9, 0.5, 1})
	}
	answer := e.answers(r, e.tr("Save"), e.tr("Cancel"))
	switch {
	case (answer == 0 || enter && !exists) && err == nil:
		then, before := e.form.then, e.name
		e.name, e.dialog, e.focus = e.form.name, nil, ""
		e.save(then)
		if e.doc.changed() {
			e.name = before // it has failed
		}
	case answer == 1:
		e.dialog, e.focus = nil, ""
	case enter:
		e.focus = "name" // correct it or press the button
	}
}

func (e *editor) unsavedWindow() {
	r := e.window(e.width, e.height, 420, 130, e.tr("The map is not saved"))
	switch e.answers(r, e.tr("Save"), e.tr("Do not save"), e.tr("Cancel")) {
	case 0:
		e.dialog = nil
		e.save(e.form.then)
	case 1:
		e.dialog = nil
		e.form.then()
	case 2:
		e.dialog = nil
	}
}

func (e *editor) mapWindow() {
	r := e.window(e.width, e.height, 460, 370, e.tr("Map"))
	y := r.y
	e.sizeRows(r, &y)
	for _, f := range []struct{ label, name string }{
		{label: "Author", name: "author"}, {label: "Link", name: "link-url"}, {label: "Description", name: "desc"}, {label: "Script at the start", name: "on_init"},
	} {
		text := fromFile(e.form.attrs[f.name].Text)
		e.label(r.x, y+5, e.tr(f.label), alignLeft, opaque)
		if e.field("map "+f.name, rect{r.x + 150, y, r.w - 150, 24}, &text, 4000) {
			e.form.attrs[f.name] = mapfile.Text(toFile(text))
		}
		y += 32
	}
	if e.form.width < e.doc.number("width") || e.form.height < e.doc.number("height") {
		e.label(r.x, y, e.tr("Objects outside will be deleted, this can be undone"), alignLeft, tint{1, 0.9, 0.5, 1})
	}
	switch e.answers(r, "OK", e.tr("Cancel")) {
	case 0:
		attrs := maps.Clone(e.form.attrs)
		attrs["width"], attrs["height"] = mapfile.Int(e.form.width), mapfile.Int(e.form.height)
		e.doc.resize(attrs)
		e.dialog, e.chosen, e.focus = nil, -1, ""
	case 1:
		e.dialog, e.focus = nil, ""
	}
}

func (e *editor) helpWindow() {
	r := e.window(e.width, e.height, 560, 430, e.tr("Help"))
	y := r.y
	for _, line := range []struct{ key, label string }{
		{key: "LMB", label: "Paint with the chosen object. A click on the same object turns it"},
		{key: "Shift+LMB", label: "Fill a rectangle with blocks"},
		{key: "RMB", label: "Erase"},
		{key: "Alt+LMB", label: "Take the object under the mouse as a brush"},
		{key: "MMB, Space+LMB", label: "Move the view"},
		{key: "WASD", label: "Move the view"},
		{key: "Wheel, + -", label: "Zoom"},
		{key: "V", label: "Select and move objects. One more click takes what is under it"},
		{key: "B / X", label: "Brush / eraser"},
		{key: "Delete", label: "Delete the selected object"},
		{key: "Ctrl+Z, Ctrl+Y", label: "Undo and redo"},
		{key: "Ctrl+S, O, N", label: "Save, open, new map"},
		{key: "F5", label: "Play this map now. The pause menu brings you back"},
		{key: "F, G", label: "Show the whole map, grid"},
	} {
		e.label(r.x, y, line.key, alignLeft, tint{0.7, 1, 0.7, 1})
		e.label(r.x+130, y, e.tr(line.label), alignLeft, opaque)
		y += 24
	}
	if e.answers(r, "OK") == 0 || e.in.pressed(ebiten.KeyF1) {
		e.dialog = nil
	}
}
