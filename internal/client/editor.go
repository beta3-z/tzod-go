package client

import (
	"errors"
	"fmt"
	"image/color"
	"math"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/vector"

	"tzod/internal/mapfile"
	"tzod/internal/protocol"
	"tzod/internal/sim"
)

// tool is what the left button does.
type tool int

const (
	toolSelect tool = iota
	toolErase
	toolBrush
)

type dragKind int

const (
	dragNone dragKind = iota
	dragPaint
	dragErase
	dragPan
	dragMove
	dragFill
	dragTurn // a click on an object, or painting if the mouse leaves it
)

const (
	editorTop    = 36
	editorSide   = 212
	editorBottom = 22
)

var zooms = []float32{0.25, 0.35, 0.5, 0.7, 1, 1.4, 2, 3}

// editor changes maps. The map is drawn by the same code as in the game.
type editor struct {
	ui
	width, height float32 // of the screen
	name          string  // empty if the map has never been saved
	doc           *mapDoc
	view          *game
	camera        sim.Vec2
	zoom          int // index in zooms

	tool    tool
	class   *mapClass
	brushes map[string]mapfile.Object
	chosen  int // index of an object, or -1
	grid    bool

	drag  dragKind
	from  sim.Vec2 // where the mouse was pressed
	last  sim.Vec2 // where it was on the previous tick
	shift sim.Vec2 // from the mouse to the object that is moved
	again bool     // the object was chosen before the click

	dialog  func() // draws the window that is open, or nil
	form    form
	message string
	bad     bool
	fresh   int // ticks to show the message
	buffer  *ebiten.Image

	play func(name string, data []byte)
	quit func()
}

// form keeps what is typed in windows.
type form struct {
	name, filter  string
	scroll        int
	width, height int
	border        bool
	attrs         map[string]mapfile.Value
	then          func() // after saving
}

func newEditor(a *assets, play func(string, []byte), quit func()) *editor {
	e := &editor{ui: ui{assets: a}, brushes: map[string]mapfile.Object{}, grid: true, play: play, quit: quit, class: &mapClasses[0]}
	e.load("", emptyMap(32, 24, true))
	return e
}

// load begins to edit a map.
func (e *editor) load(name string, m *mapfile.Map) {
	e.name, e.doc = name, newDoc(m)
	e.chosen, e.drag, e.dialog, e.tool = -1, dragNone, nil, toolBrush
	e.view = &game{
		assets: e.assets, welcome: &protocol.Welcome{}, shown: &protocol.Snapshot{}, still: true,
		walls: map[uint32]*wall{}, grid: map[[2]int][]uint32{}, water: map[[2]int]bool{}, wood: map[[2]int]bool{},
		items: map[uint32]sim.ItemState{}, bodies: map[uint32]sim.BodyState{},
	}
	e.doc.show = e.showObject
	e.showObject(-1, nil)
	for i, o := range e.doc.objects {
		e.showObject(i, o)
	}
	e.showAll()
}

func (e *editor) open(name string) error {
	data, err := e.readMap(name)
	if err != nil {
		return err
	}
	m, err := mapfile.Parse(data)
	if err != nil {
		return err
	}
	if m.Attrs["width"].Int < 1 || m.Attrs["height"].Int < 1 {
		return errors.New("unknown map size")
	}
	if e.isStock(name) && !slices.Contains(e.ownMaps, name) {
		// It will be saved as another map.
		e.load("", m)
		e.form.name = e.freeName(name)
		e.say(e.trf("%s is a map of the game, a copy will be saved", name))
		return nil
	}
	e.load(name, m)
	e.form.name = name
	return nil
}

func (e *editor) freeName(name string) string {
	for i := 2; ; i++ {
		if free := fmt.Sprintf("%s %d", name, i); !slices.Contains(e.maps, free) {
			return free
		}
	}
}

func (e *editor) say(text string)  { e.message, e.bad, e.fresh = text, false, 5*sim.TickRate }
func (e *editor) warn(text string) { e.message, e.bad, e.fresh = text, true, 8*sim.TickRate }

// showObject passes a change of the map to the picture.
func (e *editor) showObject(i int, o *mapfile.Object) {
	g := e.view
	if i < 0 {
		g.left, g.top, g.right, g.bottom = e.doc.bounds()
		return
	}
	id := uint32(i + 1)
	g.removeBody(id)
	delete(g.items, id)
	g.lamps, g.wood = nil, map[[2]int]bool{} // are found again before drawing
	if o == nil {
		return
	}
	kind := sim.KindByClass(o.Class())
	s := sim.BodyState{ID: id, Kind: kind, Pos: position(*o), Dir: sim.Vec2{X: 1}}
	switch {
	case kind.IsTurret():
		s.Aim, s.Charge = o.Float("dir", 0), 1
		if kind == sim.KindTurretMinigun || kind == sim.KindTurretGauss {
			s.Dir = sim.Direction(s.Aim)
		}
		g.bodies[id] = s
	case kind == sim.KindCrate:
		s.Dir = sim.Direction(o.Float("rotation", 0))
		s.HealthMax = crateHealth(*o)
		g.bodies[id] = s
	case isStatic(kind):
		s.Corner = uint8(max(0, o.Int("corner", o.Int(`"corner"`, 0))) % 5)
		g.setWall(s, o.String("texture"))
	case classOf(o.Class()) != nil && classOf(o.Class()).layer == layerItem:
		g.items[id] = sim.ItemState{ID: id, Kind: kind, Pos: s.Pos, Dir: s.Dir, Visible: true, Dropped: true}
	}
}

// crateHealth is not zero if the map does not have it.
func crateHealth(o mapfile.Object) float32 { return o.Float("health_max", 1) }

// refresh finds the objects that the picture keeps without indexes.
func (e *editor) refresh() {
	if e.view.lamps != nil {
		return
	}
	e.view.lamps = []lamp{}
	for _, o := range e.doc.objects {
		if o == nil {
			continue
		}
		switch o.Class() {
		case "wood":
			e.view.wood[blockAt(position(*o))] = true
		case "spotlight":
			e.view.lamps = append(e.view.lamps, lamp{position(*o), sim.Direction(o.Float("dir", 0))})
		}
	}
}

// Places on the screen.

func (e *editor) canvas() rect {
	return rect{0, editorTop, e.width - editorSide, e.height - editorTop - editorBottom}
}

func (e *editor) scale() float32 { return zooms[e.zoom] }

func (e *editor) toWorld(x, y float32) sim.Vec2 {
	r := e.canvas()
	return e.camera.Add(sim.Vec2{X: x - r.x - r.w/2, Y: y - r.y - r.h/2}.Mul(1 / e.scale()))
}

func (e *editor) toScreen(p sim.Vec2) sim.Vec2 {
	r := e.canvas()
	return p.Sub(e.camera).Mul(e.scale()).Add(sim.Vec2{X: r.x + r.w/2, Y: r.y + r.h/2})
}

func (e *editor) screenRect(center sim.Vec2, size float32) rect {
	p := e.toScreen(center)
	size *= e.scale()
	return rect{p.X - size/2, p.Y - size/2, size, size}
}

// showAll chooses the largest scale at which the whole map is seen.
func (e *editor) showAll() {
	left, top, right, bottom := e.doc.bounds()
	e.camera = sim.Vec2{X: (left + right) / 2, Y: (top + bottom) / 2}
	r := e.canvas()
	e.zoom = 0
	for i, z := range zooms {
		if z <= 1 && (right-left)*z <= r.w && (bottom-top)*z <= r.h {
			e.zoom = i
		}
	}
}

// zoomBy keeps the point under the mouse in its place.
func (e *editor) zoomBy(k int) {
	before := e.toWorld(e.in.x, e.in.y)
	e.zoom = max(0, min(len(zooms)-1, e.zoom+k))
	e.camera = e.camera.Add(before.Sub(e.toWorld(e.in.x, e.in.y)))
}

func (e *editor) update(in input, width, height int) {
	if first := e.width == 0; first {
		e.width, e.height = float32(width), float32(height)
		e.showAll()
	}
	e.width, e.height = float32(width), float32(height)
	e.fresh = max(0, e.fresh-1)
	e.begin(in)
	e.modal = e.dialog != nil
	e.toolbar()
	e.sidebar()
	e.status()
	if e.dialog != nil {
		e.drag = dragNone // the button may be released while the window is open
		if e.in.pressed(ebiten.KeyEscape) && e.focus == "" {
			e.dialog = nil
		} else {
			e.dialog()
		}
	} else {
		e.keys()
		e.mouse()
	}
	e.showTip(e.width)
	if e.focus == "" && e.drag == dragNone {
		e.doc.commit() // typing and dragging are single steps
	}
	left, top, right, bottom := e.doc.bounds()
	e.camera = sim.Vec2{X: max(left, min(right, e.camera.X)), Y: max(top, min(bottom, e.camera.Y))}
}

func (e *editor) keys() {
	in := &e.in
	if e.focus != "" {
		return
	}
	if in.command() {
		switch {
		case in.pressed(ebiten.KeyZ) && in.held(ebiten.KeyShift), in.pressed(ebiten.KeyY):
			e.redoStep()
		case in.pressed(ebiten.KeyZ):
			e.undoStep()
		case in.pressed(ebiten.KeyS):
			e.save(nil)
		case in.pressed(ebiten.KeyO):
			e.leave(e.showOpen)
		case in.pressed(ebiten.KeyN):
			e.leave(e.showNew)
		}
		return
	}
	switch {
	case in.pressed(ebiten.KeyF1):
		e.dialog = e.helpWindow
	case in.pressed(ebiten.KeyF5):
		e.try()
	case in.pressed(ebiten.KeyG):
		e.grid = !e.grid
	case in.pressed(ebiten.KeyV):
		e.tool = toolSelect
	case in.pressed(ebiten.KeyX):
		e.tool = toolErase
	case in.pressed(ebiten.KeyB):
		e.tool = toolBrush
	case in.pressed(ebiten.KeyF):
		e.showAll()
	case in.pressed(ebiten.KeyEqual), in.pressed(ebiten.KeyPageUp):
		e.zoomBy(1)
	case in.pressed(ebiten.KeyMinus), in.pressed(ebiten.KeyPageDown):
		e.zoomBy(-1)
	case (in.pressed(ebiten.KeyDelete) || in.pressed(ebiten.KeyBackspace)) && e.chosen >= 0:
		e.doc.set(e.chosen, nil)
		e.letGo()
	case in.pressed(ebiten.KeyEscape):
		switch {
		case e.chosen >= 0:
			e.letGo()
		case e.tool != toolSelect:
			e.tool = toolSelect
		default:
			e.leave(e.quit)
		}
	}
	const speed = 10
	way := sim.Vec2{}
	for key, d := range map[ebiten.Key]sim.Vec2{
		ebiten.KeyA: {X: -1}, ebiten.KeyArrowLeft: {X: -1}, ebiten.KeyD: {X: 1}, ebiten.KeyArrowRight: {X: 1},
		ebiten.KeyW: {Y: -1}, ebiten.KeyArrowUp: {Y: -1}, ebiten.KeyS: {Y: 1}, ebiten.KeyArrowDown: {Y: 1},
	} {
		if in.held(key) {
			way = way.Add(d)
		}
	}
	e.camera = e.camera.Add(way.Mul(speed / e.scale()))
}

// letGo forgets the chosen object and stops dragging. Call it when objects
// change not by the mouse, the button may still be held then.
func (e *editor) letGo() { e.chosen, e.drag = -1, dragNone }

func (e *editor) undoStep() {
	e.letGo()
	e.doc.goBack()
}

func (e *editor) redoStep() {
	e.letGo()
	e.doc.goForward()
}

// brush returns what is painted now. Its properties are kept for every class.
func (e *editor) brush() mapfile.Object {
	if o, ok := e.brushes[e.class.name]; ok {
		return o
	}
	return e.class.brush()
}

// pick makes a brush of an object.
func (e *editor) pick(i int) {
	o := *e.doc.objects[i]
	c := classOf(o.Class())
	e.class, e.tool, e.chosen = c, toolBrush, -1
	b := c.brush()
	for _, p := range c.props {
		// Names are unique, and scripts belong to their objects.
		if v, ok := o.Get(p.name); ok && (p.kind != propText || p.name == "texture") {
			b = b.With(p.name, v)
		}
	}
	e.brushes[c.name] = b
}

func (e *editor) mouse() {
	in := &e.in
	p := e.toWorld(in.x, in.y)
	inside := e.canvas().has(in.x, in.y) && !e.over
	if in.left.pressed || in.right.pressed || in.middle.pressed {
		if inside {
			e.focus = ""
			e.doc.commit()
			e.press(p)
		}
	}
	if inside && in.wheelY != 0 {
		switch {
		case in.command() || abs(in.wheelY) >= 1:
			e.zoomBy(map[bool]int{true: 1, false: -1}[in.wheelY > 0])
		default: // a touchpad
			e.camera = e.camera.Sub(sim.Vec2{X: in.wheelX, Y: in.wheelY}.Mul(20 / e.scale()))
		}
	}
	e.dragTo(p)
	e.last = e.toWorld(in.x, in.y)
	if e.drag != dragNone && !in.left.down && !in.right.down && !in.middle.down {
		e.release(p)
		e.drag = dragNone
	}
}

func (e *editor) press(p sim.Vec2) {
	in := &e.in
	e.from, e.last = p, p
	i := e.doc.find(p)
	switch {
	case in.middle.pressed || in.left.pressed && in.held(ebiten.KeySpace):
		e.drag = dragPan
	case in.right.pressed:
		e.drag, e.chosen = dragErase, -1
	case in.held(ebiten.KeyAlt):
		if i >= 0 {
			e.pick(i)
		}
	case e.tool == toolErase:
		e.drag, e.chosen = dragErase, -1
	case e.tool == toolSelect:
		if e.again = e.chosen >= 0 && slices.Contains(e.doc.all(p), e.chosen); e.again {
			i = e.chosen // maybe it is under something else
		}
		if e.chosen = i; i >= 0 {
			e.drag, e.shift = dragMove, position(*e.doc.objects[i]).Sub(p)
		}
	case in.held(ebiten.KeyShift) && e.class.size == block && e.class.align == block:
		e.drag = dragFill
	case e.doc.findClass(p, e.class) >= 0:
		e.drag = dragTurn
	default:
		if e.drag = dragPaint; e.doc.place(e.brush(), p) < 0 {
			e.warn(e.tr("There is no room here"))
		}
	}
}

func (e *editor) dragTo(p sim.Vec2) {
	switch e.drag {
	case dragPan:
		e.camera = e.camera.Add(e.last.Sub(p))
	case dragTurn:
		if e.class.snap(p) != e.class.snap(e.from) {
			e.drag = dragPaint
		}
	case dragPaint, dragErase:
		// The mouse may pass several blocks in one tick.
		way := p.Sub(e.last)
		n := int(way.Len()/(block/2)) + 1
		for k := range n {
			q := e.last.Add(way.Mul(float32(k+1) / float32(n)))
			if e.drag == dragErase {
				if i := e.doc.find(q); i >= 0 {
					e.doc.set(i, nil)
				}
			} else if e.class.layer == layerSolid || e.class.layer == layerWood {
				e.doc.place(e.brush(), q)
			}
		}
	case dragMove:
		if e.chosen < 0 {
			break
		}
		if o := e.doc.objects[e.chosen]; o != nil {
			if c := classOf(o.Class()); p.Sub(e.from).Len() > 4 {
				if q := c.snap(p.Add(e.shift)); q != position(*o) && e.doc.inside(q) {
					moved := at(*o, q)
					e.doc.set(e.chosen, &moved)
				}
			}
		}
	}
}

func (e *editor) release(p sim.Vec2) {
	switch e.drag {
	case dragTurn:
		if i := e.doc.findClass(p, e.class); i >= 0 {
			o := e.class.turned(*e.doc.objects[i])
			e.doc.set(i, &o)
			e.brushes[e.class.name] = e.keepTurn(o)
		}
	case dragMove:
		if list := e.doc.all(p); e.again && p.Sub(e.from).Len() <= 4 && len(list) > 1 {
			e.chosen = list[(slices.Index(list, e.chosen)+1)%len(list)]
		}
	case dragFill:
		e.eachInFill(p, func(q sim.Vec2) { e.doc.place(e.brush(), q) })
	}
}

// keepTurn makes the brush paint in the same direction.
func (e *editor) keepTurn(o mapfile.Object) mapfile.Object {
	b := e.brush()
	for _, name := range []string{"corner", "dir"} {
		if v, ok := o.Get(name); ok {
			b = b.With(name, v)
		}
	}
	return b
}

func (e *editor) eachInFill(p sim.Vec2, f func(q sim.Vec2)) {
	a, b := e.class.snap(e.from), e.class.snap(p)
	left, top, right, bottom := e.doc.bounds()
	for y := max(top+block/2, min(a.Y, b.Y)); y <= min(bottom-block/2, max(a.Y, b.Y)); y += block {
		for x := max(left+block/2, min(a.X, b.X)); x <= min(right-block/2, max(a.X, b.X)); x += block {
			f(sim.Vec2{X: x, Y: y})
		}
	}
}

// try plays the map as it is now.
func (e *editor) try() {
	e.drag = dragNone
	e.doc.commit()
	if p := e.doc.problems(); len(p) > 0 {
		e.warn(e.tr(p[0]))
		return
	}
	data, err := e.doc.file().Encode()
	if err == nil {
		err = playable(data)
	}
	if err != nil {
		e.warn(e.trf("Error: %s", e.tr(err.Error())))
		return
	}
	name := e.name
	if name == "" {
		name = "new map"
	}
	e.warnLocal(data)
	e.play(name, data)
}

// warnLocal tells if others will not be able to receive the map.
func (e *editor) warnLocal(data []byte) {
	if _, err := mapfile.Pack(data); err != nil {
		e.warn(e.trf("Only for this computer: %s", e.tr(err.Error())))
	}
}

// save writes the map and then calls the function, if any. A new map needs a
// name first.
func (e *editor) save(then func()) {
	e.doc.commit()
	if e.name == "" {
		e.form.then, e.dialog, e.focus = then, e.saveWindow, "name"
		return
	}
	data, err := e.doc.file().Encode()
	if err == nil {
		err = writeMap(e.name, data)
	}
	if err != nil {
		e.warn(e.trf("Error: %s", err))
		return
	}
	e.doc.markSaved()
	if err := e.findMaps(); err != nil {
		e.warn(e.trf("Error: %s", err))
		return
	}
	e.say(e.trf("Saved: %s", e.name))
	e.warnLocal(data)
	if p := e.doc.problems(); len(p) > 0 {
		e.warn(e.tr(p[0]))
	}
	if then != nil {
		then()
	}
}

// leave asks about changes that are not saved and then does what is asked.
func (e *editor) leave(next func()) {
	if !e.doc.changed() {
		next()
		return
	}
	e.form.then = next
	e.dialog = e.unsavedWindow
}

// Texts in files are in Windows-1251.

func fromFile(s string) string {
	if utf8.ValidString(s) {
		return s
	}
	var b strings.Builder
	for _, c := range []byte(s) {
		b.WriteRune(rune1251(c))
	}
	return b.String()
}

func rune1251(c byte) rune {
	switch {
	case c < 0x80:
		return rune(c)
	case c >= 0xc0:
		return '\u0410' + rune(c-0xc0)
	case c == 0xa8:
		return '\u0401'
	case c == 0xb8:
		return '\u0451'
	case c == 0xab, c == 0xbb:
		return rune(c)
	}
	return '?'
}

func toFile(s string) string {
	b := make([]byte, 0, len(s))
	for _, r := range s {
		b = append(b, byte(cp1251(r)))
	}
	return string(b)
}

// Drawing.

func (e *editor) drawTo(screen *ebiten.Image) {
	e.refresh()
	r, k := e.canvas(), e.scale()
	w, h := int(math.Ceil(float64(r.w/k)))+2, int(math.Ceil(float64(r.h/k)))+2
	if e.buffer == nil || e.buffer.Bounds().Dx() != w || e.buffer.Bounds().Dy() != h {
		e.buffer = ebiten.NewImage(w, h)
	}
	e.view.camera = e.camera
	e.view.draw(e.buffer)
	op := &ebiten.DrawImageOptions{Filter: ebiten.FilterLinear}
	if k == float32(int(k)) {
		op.Filter = ebiten.FilterNearest
	}
	corner := e.toScreen(e.view.view(w, h))
	op.GeoM.Scale(float64(k), float64(k))
	op.GeoM.Translate(float64(corner.X), float64(corner.Y))
	screen.DrawImage(e.buffer, op)

	if e.grid && k >= 0.5 {
		e.drawGrid(screen)
	}
	left, top, right, bottom := e.doc.bounds()
	a, b := e.toScreen(sim.Vec2{X: left, Y: top}), e.toScreen(sim.Vec2{X: right, Y: bottom})
	strokeRect(screen, rect{a.X - 1, a.Y - 1, b.X - a.X + 2, b.Y - a.Y + 2}, color.RGBA{120, 160, 130, 255})
	for i, o := range e.doc.objects {
		if o != nil {
			e.drawMark(screen, i, *o)
		}
	}
	e.drawPointer(screen)
	e.show(screen)
}

func (e *editor) drawGrid(screen *ebiten.Image) {
	left, top, right, bottom := e.doc.bounds()
	r := e.canvas()
	line := color.NRGBA{255, 255, 255, 22}
	for x := left; x <= right; x += block {
		if p := e.toScreen(sim.Vec2{X: x}); p.X >= r.x && p.X < r.x+r.w {
			from, to := e.toScreen(sim.Vec2{Y: top}).Y, e.toScreen(sim.Vec2{Y: bottom}).Y
			fillRect(screen, rect{float32(math.Round(float64(p.X))), max(r.y, from), 1, min(r.y+r.h, to) - max(r.y, from)}, line)
		}
	}
	for y := top; y <= bottom; y += block {
		if p := e.toScreen(sim.Vec2{Y: y}); p.Y >= r.y && p.Y < r.y+r.h {
			from, to := e.toScreen(sim.Vec2{X: left}).X, e.toScreen(sim.Vec2{X: right}).X
			fillRect(screen, rect{max(r.x, from), float32(math.Round(float64(p.Y))), min(r.x+r.w, to) - max(r.x, from), 1}, line)
		}
	}
}

// drawMark shows what is not seen in the game.
func (e *editor) drawMark(screen *ebiten.Image, i int, o mapfile.Object) {
	c := classOf(o.Class())
	if c == nil || c.layer != layerMark && c.layer != layerLamp {
		return
	}
	p := e.toScreen(position(o))
	switch o.Class() {
	case "spotlight":
		shine := color.NRGBA{255, 240, 130, 220}
		if o.Int("active", 1) == 0 {
			shine.A = 70
		}
		for _, side := range [3]float32{-0.35, 0, 0.35} {
			ray := sim.Direction(o.Float("dir", 0) + side).Mul(block * e.scale())
			vector.StrokeLine(screen, p.X+ray.X*0.45, p.Y+ray.Y*0.45, p.X+ray.X, p.Y+ray.Y, 1.5, shine, true)
		}
	case "respawn_point":
		drawPoint(e.assets, screen, p, block*e.scale(), sim.Direction(o.Float("dir", 0)), 0.75)
	case "trigger":
		r := o.Float("radius", 1) * block * e.scale()
		vector.StrokeCircle(screen, p.X, p.Y, r, 1.5, color.NRGBA{255, 200, 60, 200}, true)
		vector.FillCircle(screen, p.X, p.Y, 4, color.RGBA{255, 200, 60, 255}, true)
	}
	if team := o.Int("team", 0); team > 0 {
		drawText(screen, e.font(), fmt.Sprint(team), p.X, p.Y-e.font().height/2, alignCenter, tint{1, 1, 0.4, 1})
	}
}

func drawPoint(a *assets, dst *ebiten.Image, p sim.Vec2, size float32, dir sim.Vec2, alpha float32) {
	c := &canvas{dst: dst, sprites: a.sprites}
	c.sized(a.sprites.get("skin/neutral"), 0, fade(alpha), p, dir, size*1.4, size*1.4)
	end, side := p.Add(dir.Mul(size*0.85)), dir.Perp().Mul(size*0.2)
	back := p.Add(dir.Mul(size * 0.55))
	line := color.RGBA{90, 240, 120, 255}
	vector.StrokeLine(dst, p.X, p.Y, end.X, end.Y, 2, line, true)
	for _, q := range [2]sim.Vec2{back.Add(side), back.Sub(side)} {
		vector.StrokeLine(dst, end.X, end.Y, q.X, q.Y, 2, line, true)
	}
}

// drawPointer shows what a click would do.
func (e *editor) drawPointer(screen *ebiten.Image) {
	outline := func(i int, c color.Color, width float32) {
		o := e.doc.objects[i]
		size := float32(block)
		if class := classOf(o.Class()); class != nil {
			size = class.size
		}
		r := e.screenRect(position(*o), size)
		vector.StrokeRect(screen, r.x, r.y, r.w, r.h, width, c, false)
	}
	if e.chosen >= 0 && e.doc.objects[e.chosen] != nil {
		outline(e.chosen, color.RGBA{70, 240, 255, 255}, 2)
	}
	if e.over || e.dialog != nil || !e.canvas().has(e.in.x, e.in.y) || e.drag == dragPan {
		return
	}
	p := e.toWorld(e.in.x, e.in.y)
	green, red := color.RGBA{90, 240, 120, 255}, color.RGBA{255, 80, 60, 255}
	i, same := e.doc.find(p), e.doc.findClass(p, e.class)
	switch {
	case e.drag == dragFill:
		e.eachInFill(p, func(q sim.Vec2) {
			strokeRect(screen, e.screenRect(q, block), green)
		})
	case e.tool == toolErase || e.drag == dragErase:
		if i >= 0 {
			outline(i, red, 2)
		}
	case e.tool == toolSelect || e.in.held(ebiten.KeyAlt):
		if i >= 0 && i != e.chosen {
			outline(i, color.NRGBA{255, 255, 255, 160}, 1)
		}
	case same >= 0 && e.drag != dragPaint:
		outline(same, color.RGBA{255, 220, 80, 255}, 2)
	default:
		q := e.class.snap(p)
		_, ok := e.doc.conflicts(e.class, q)
		r := e.screenRect(q, e.class.size)
		if c := green; ok {
			e.drawIcon(screen, e.brush(), r, 0.6)
			strokeRect(screen, r, c)
		} else {
			strokeRect(screen, r, red)
		}
	}
}

// drawIcon draws an object to fill a square.
func (e *editor) drawIcon(dst *ebiten.Image, o mapfile.Object, r rect, alpha float32) {
	c := &canvas{dst: dst, sprites: e.sprites}
	center, dir := sim.Vec2{X: r.x + r.w/2, Y: r.y + r.h/2}, sim.Direction(o.Float("dir", 0))
	put := func(name string, frame int, dir sim.Vec2, part float32) {
		s := e.sprites.get(name)
		k := r.w * part / max(s.width, s.height)
		c.sized(s, frame, fade(alpha), center, dir, s.width*k, s.height*k)
	}
	right := sim.Vec2{X: 1}
	kind := sim.KindByClass(o.Class())
	switch {
	case kind == sim.KindBrick || kind == sim.KindConcrete:
		put(wallSprite(kind, o.Int("corner", 0)%5), 0, right, 1)
	case kind == sim.KindWater:
		put("water", 4, right, 1)
	case o.Class() == "wood":
		put("wood", 4, right, 1)
	case kind == sim.KindCrate:
		put(crateSprite(crateHealth(o)), 0, right, 1)
	case kind == sim.KindUserObject:
		name := o.String("texture")
		if e.sprites[name] == nil {
			name = "turret_platform"
		}
		put(name, 0, right, 1)
	case kind == sim.KindSpawnPoint:
		drawPoint(e.assets, dst, center, r.w*0.75, dir, alpha)
	case kind == sim.KindTrigger:
		vector.StrokeCircle(dst, center.X, center.Y, r.w*0.4, 1.5, color.NRGBA{255, 200, 60, 200}, true)
		vector.FillCircle(dst, center.X, center.Y, 3, color.RGBA{255, 200, 60, 255}, true)
	case o.Class() == "spotlight":
		put("spotlight", 0, dir, 1)
	case kind.IsTurret():
		platform, gun := turretSprites(kind)
		put(platform, len(e.sprites.get(platform).frames)-1, right, 1)
		put(gun, 0, dir, 0.8)
	case gunSprites[kind] != "":
		put(gunSprites[kind], 0, right, 0.9)
	default:
		put(itemSprites[kind], 0, right, 0.8)
	}
}
