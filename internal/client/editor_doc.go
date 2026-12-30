package client

import (
	"cmp"
	"maps"
	"math"
	"slices"

	"tzod/internal/mapfile"
	"tzod/internal/sim"
)

type mapLayer int

const (
	layerSolid mapLayer = iota
	layerItem
	layerMark
	layerLamp
	layerWood
)

type propKind int

const (
	propCorner propKind = iota
	propAngle
	propInt
	propFloat
	propBool
	propText
)

type mapProp struct {
	name, label  string
	kind         propKind
	def          float32
	lo, hi, step float32
}

type mapClass struct {
	name, label   string
	layer         mapLayer
	size          float32
	align, offset float32
	turn          int
	props         []mapProp
}

var (
	propName  = mapProp{name: "name", label: "Name", kind: propText}
	propHits  = []mapProp{propName, {name: "on_destroy", label: "On destroy", kind: propText}, {name: "on_damage", label: "On damage", kind: propText}}
	propTeam  = mapProp{name: "team", label: "Team", kind: propInt, hi: sim.MaxTeam, step: 1}
	propAimed = mapProp{name: "dir", label: "Direction", kind: propAngle}
)

func wallClass(name, label string) mapClass {
	return mapClass{name: name, label: label, layer: layerSolid, size: block, align: block, offset: block / 2,
		props: append([]mapProp{{name: "corner", label: "Shape", kind: propCorner}}, propHits...)}
}

func turretClass(name, label string, turn int) mapClass {
	return mapClass{name: name, label: label, layer: layerSolid, size: 2 * block, align: block, turn: turn,
		props: append([]mapProp{propTeam, propAimed, {name: "sight_radius", label: "Sight", kind: propFloat, def: 16 * block, lo: block, hi: 64 * block, step: block}}, propHits...)}
}

func itemClass(name, label string, respawn float32) mapClass {
	return mapClass{name: name, label: label, layer: layerItem, size: block, align: block / 2,
		props: []mapProp{{name: "respawn_time", label: "Comes back, s", kind: propFloat, def: respawn, hi: 600, step: 1}, propName, {name: "on_pickup", label: "On pickup", kind: propText}}}
}

var mapClasses = []mapClass{
	wallClass("wall_concrete", "Concrete"),
	wallClass("wall_brick", "Brick"),
	{name: "water", label: "Water", layer: layerSolid, size: block, align: block, offset: block / 2, props: propHits},
	{name: "wood", label: "Wood", layer: layerWood, size: block, align: block, offset: block / 2},
	{name: "crate", label: "Crate", layer: layerSolid, size: block, align: block / 2, props: propHits},

	{name: "respawn_point", label: "Respawn point", layer: layerMark, size: block, align: block / 2, turn: 8, props: []mapProp{propTeam, propAimed, propName}},
	{name: "spotlight", label: "Spotlight", layer: layerLamp, size: block, align: block / 2, turn: 16, props: []mapProp{{name: "active", label: "Shines", kind: propBool, def: 1}, propAimed, propName}},
	{name: "trigger", label: "Trigger", layer: layerMark, size: block, align: block / 2, props: []mapProp{
		{name: "radius", label: "Radius, blocks", kind: propFloat, def: 1, lo: 1, hi: 100, step: 1},
		{name: "team", label: "Team", kind: propInt, hi: sim.MaxTeam, step: 1},
		{name: "active", label: "Works", kind: propBool, def: 1},
		{name: "only_human", label: "Only people", kind: propBool},
		{name: "only_visible", label: "Only in sight", kind: propBool, def: 1},
		propName, {name: "on_enter", label: "On enter", kind: propText}, {name: "on_leave", label: "On leave", kind: propText},
	}},
	{name: "user_object", label: "Base", layer: layerSolid, size: 2 * block, align: block / 2, props: append([]mapProp{{name: "texture", label: "Picture", kind: propText}}, propHits...)},

	turretClass("turret_cannon", "Cannon turret", 16),
	turretClass("turret_rocket", "Rocket turret", 16),
	turretClass("turret_minigun", "Minigun turret", 4),
	turretClass("turret_gauss", "Gauss turret", 4),

	itemClass("weap_minigun", "Minigun", 6), itemClass("weap_cannon", "Cannon", 6),
	itemClass("weap_autocannon", "Autocannon", 6), itemClass("weap_rockets", "Rockets", 6),
	itemClass("weap_plazma", "Plasma", 6), itemClass("weap_gauss", "Gauss", 6),
	itemClass("weap_ripper", "Ripper", 6), itemClass("weap_zippo", "Flamethrower", 6),
	itemClass("weap_ram", "Ram", 6), itemClass("weap_bfg", "BFG", 6),
	itemClass("pu_health", "Health", 15), itemClass("pu_shield", "Shield", 30),
	itemClass("pu_booster", "Booster", 30), itemClass("pu_shock", "Shock", 15), itemClass("pu_mine", "Mine", 15),
}

func classOf(name string) *mapClass {
	i := slices.IndexFunc(mapClasses, func(c mapClass) bool { return c.name == name })
	if i < 0 {
		return nil
	}
	return &mapClasses[i]
}

func (c *mapClass) snap(p sim.Vec2) sim.Vec2 {
	near := func(x float32) float32 {
		return float32(math.Floor(float64((x-c.offset)/c.align)+0.5))*c.align + c.offset
	}
	return sim.Vec2{X: near(p.X), Y: near(p.Y)}
}

func (c *mapClass) brush() mapfile.Object {
	o := mapfile.NewObject(c.name).With("x", mapfile.Float(0)).With("y", mapfile.Float(0))
	for _, p := range c.props {
		o = o.With(p.name, p.value(p.def))
	}
	switch c.name {
	case "crate":
		for _, p := range []struct {
			name string
			x    float32
		}{{"health", 30}, {"health_max", 30}, {"inv_m", 1}, {"inv_i", 1. / 34}, {"percussion", 1}, {"fragility", 1}, {"Nx", 400}, {"Ny", 400}, {"Nw", 40}, {"rotation", 0}} {
			o = o.With(p.name, mapfile.Float(p.x))
		}
	case "user_object":
		o = o.With("texture", mapfile.Text("user/base"))
	}
	return o
}

func (p mapProp) value(x float32) mapfile.Value {
	switch p.kind {
	case propText:
		return mapfile.Text("")
	case propAngle, propFloat:
		return mapfile.Float(x)
	}
	return mapfile.Int(int(x))
}

func (p mapProp) get(o mapfile.Object) float32 {
	v, ok := o.Get(p.name)
	switch {
	case !ok:
		return p.def
	case v.Type == mapfile.TypeInt:
		return float32(v.Int)
	}
	return v.Float
}

func position(o mapfile.Object) sim.Vec2 { return sim.Vec2{X: o.Float("x", 0), Y: o.Float("y", 0)} }

func at(o mapfile.Object, p sim.Vec2) mapfile.Object {
	return o.With("x", mapfile.Float(p.X)).With("y", mapfile.Float(p.Y))
}

func (c *mapClass) turned(o mapfile.Object) mapfile.Object {
	if len(c.props) > 0 && c.props[0].kind == propCorner {
		return o.With("corner", mapfile.Int((o.Int("corner", 0)+1)%5))
	}
	if c.turn > 0 {
		step := 2 * math.Pi / float64(c.turn)
		n := math.Floor(float64(o.Float("dir", 0))/step+0.5) + 1
		return o.With("dir", mapfile.Float(float32(math.Mod(n, float64(c.turn))*step)))
	}
	return o
}

type change struct {
	index         int
	before, after *mapfile.Object
	attrs         [2]map[string]mapfile.Value
}

type step struct {
	id      int
	changes []change
}

type mapDoc struct {
	attrs   map[string]mapfile.Value
	objects []*mapfile.Object
	cells   map[[2]int][]int

	show func(index int, o *mapfile.Object)

	now        []change
	undo, redo []step
	steps      int
	saved      int
}

func newDoc(m *mapfile.Map) *mapDoc {
	d := &mapDoc{attrs: maps.Clone(m.Attrs), cells: map[[2]int][]int{}, show: func(int, *mapfile.Object) {}}
	for _, o := range m.Objects {
		d.objects = append(d.objects, nil)
		d.put(len(d.objects)-1, &o)
	}
	return d
}

func emptyMap(width, height int, border bool) *mapfile.Map {
	m := &mapfile.Map{Attrs: map[string]mapfile.Value{
		"type": mapfile.Text("deathmatch"), "version": mapfile.Text("tzod-go"),
		"width": mapfile.Int(width), "height": mapfile.Int(height),
	}}
	if border {
		wall := classOf("wall_concrete").brush()
		for y := range height {
			for x := range width {
				if x == 0 || y == 0 || x == width-1 || y == height-1 {
					m.Objects = append(m.Objects, at(wall, sim.Vec2{X: (float32(x) + 0.5) * block, Y: (float32(y) + 0.5) * block}))
				}
			}
		}
	}
	return m
}

func (d *mapDoc) file() *mapfile.Map {
	m := &mapfile.Map{Attrs: d.attrs}
	for _, o := range d.objects {
		if o != nil {
			m.Objects = append(m.Objects, *o)
		}
	}
	return m
}

func (d *mapDoc) number(name string) int { return int(d.attrs[name].Int) }

func (d *mapDoc) bounds() (left, top, right, bottom float32) {
	x, y := d.number("west_bound"), d.number("north_bound")
	return float32(x * block), float32(y * block), float32((x + d.number("width")) * block), float32((y + d.number("height")) * block)
}

func (d *mapDoc) inside(p sim.Vec2) bool {
	left, top, right, bottom := d.bounds()
	return p.X >= left && p.X <= right && p.Y >= top && p.Y <= bottom
}

func (d *mapDoc) put(i int, o *mapfile.Object) {
	if old := d.objects[i]; old != nil {
		cell := blockAt(position(*old))
		d.cells[cell] = slices.DeleteFunc(d.cells[cell], func(j int) bool { return j == i })
	}
	d.objects[i] = o
	if o != nil {
		cell := blockAt(position(*o))
		d.cells[cell] = append(d.cells[cell], i)
	}
	d.show(i, o)
}

func (d *mapDoc) set(i int, o *mapfile.Object) {
	before := d.objects[i]
	if before == o || before != nil && o != nil && before.Equal(*o) {
		return
	}
	d.now = append(d.now, change{index: i, before: before, after: o})
	d.put(i, o)
}

func (d *mapDoc) add(o mapfile.Object) int {
	d.objects = append(d.objects, nil)
	d.set(len(d.objects)-1, &o)
	return len(d.objects) - 1
}

func (d *mapDoc) setAttrs(attrs map[string]mapfile.Value) {
	if maps.Equal(d.attrs, attrs) {
		return
	}
	d.now = append(d.now, change{index: -1, attrs: [2]map[string]mapfile.Value{d.attrs, attrs}})
	d.attrs = attrs
	d.show(-1, nil)
}

func (d *mapDoc) commit() {
	if len(d.now) == 0 {
		return
	}
	d.steps++
	d.undo, d.redo, d.now = append(d.undo, step{d.steps, d.now}), nil, nil
}

func (d *mapDoc) goBack() {
	d.commit()
	if len(d.undo) == 0 {
		return
	}
	s := d.undo[len(d.undo)-1]
	d.undo, d.redo = d.undo[:len(d.undo)-1], append(d.redo, s)
	for _, c := range slices.Backward(s.changes) {
		d.apply(c.index, c.before, c.attrs[0])
	}
}

func (d *mapDoc) goForward() {
	d.commit()
	if len(d.redo) == 0 {
		return
	}
	s := d.redo[len(d.redo)-1]
	d.redo, d.undo = d.redo[:len(d.redo)-1], append(d.undo, s)
	for _, c := range s.changes {
		d.apply(c.index, c.after, c.attrs[1])
	}
}

func (d *mapDoc) apply(i int, o *mapfile.Object, attrs map[string]mapfile.Value) {
	if i >= 0 {
		d.put(i, o)
		return
	}
	d.attrs = attrs
	d.show(-1, nil)
}

func (d *mapDoc) current() int {
	if len(d.undo) == 0 {
		return 0
	}
	return d.undo[len(d.undo)-1].id
}

func (d *mapDoc) markSaved() { d.commit(); d.saved = d.current() }

func (d *mapDoc) changed() bool { return len(d.now) > 0 || d.current() != d.saved }

func (d *mapDoc) near(p sim.Vec2, f func(i int, o mapfile.Object, c *mapClass)) {
	cell := blockAt(p)
	for y := cell[1] - 2; y <= cell[1]+2; y++ {
		for x := cell[0] - 2; x <= cell[0]+2; x++ {
			for _, i := range slices.Clone(d.cells[[2]int{x, y}]) {
				if o := d.objects[i]; o != nil {
					if c := classOf(o.Class()); c != nil {
						f(i, *o, c)
					}
				}
			}
		}
	}
}

func (d *mapDoc) all(p sim.Vec2) []int {
	var list []int
	d.near(p, func(i int, o mapfile.Object, c *mapClass) {
		if way := position(o).Sub(p); max(abs(way.X), abs(way.Y)) < c.size/2 {
			list = append(list, i)
		}
	})
	slices.SortFunc(list, func(i, j int) int {
		return cmp.Or(int(d.classAt(j).layer-d.classAt(i).layer), j-i)
	})
	return list
}

func (d *mapDoc) classAt(i int) *mapClass { return classOf(d.objects[i].Class()) }

func (d *mapDoc) find(p sim.Vec2) int {
	if list := d.all(p); len(list) > 0 {
		return list[0]
	}
	return -1
}

func (d *mapDoc) findClass(p sim.Vec2, c *mapClass) int {
	list := d.all(p)
	if i := slices.IndexFunc(list, func(i int) bool { return d.classAt(i) == c }); i >= 0 {
		return list[i]
	}
	return -1
}

func abs(x float32) float32 { return max(x, -x) }

func (d *mapDoc) conflicts(c *mapClass, p sim.Vec2) (replace []int, ok bool) {
	ok = d.inside(p)
	d.near(p, func(i int, o mapfile.Object, other *mapClass) {
		way := position(o).Sub(p)
		if max(abs(way.X), abs(way.Y)) >= (c.size+other.size)/2 {
			return
		}
		solid := c.layer == layerSolid && (other.layer == layerItem || other.name == "respawn_point") ||
			other.layer == layerSolid && (c.layer == layerItem || c.name == "respawn_point")
		switch {
		case solid || c.layer == other.layer && other.size > c.size:
			ok = false
		case c.layer == other.layer:
			replace = append(replace, i)
		}
	})
	return replace, ok
}

func (d *mapDoc) place(o mapfile.Object, p sim.Vec2) int {
	c := classOf(o.Class())
	p = c.snap(p)
	replace, ok := d.conflicts(c, p)
	if !ok {
		return -1
	}
	o = at(o, p)
	if len(replace) == 1 && d.objects[replace[0]].Equal(o) {
		return replace[0]
	}
	for _, i := range replace {
		d.set(i, nil)
	}
	return d.add(o)
}

func (d *mapDoc) resize(attrs map[string]mapfile.Value) {
	d.setAttrs(attrs)
	left, top, right, bottom := d.bounds()
	for i, o := range d.objects {
		if o == nil {
			continue
		}
		if p := position(*o); p.X < left || p.Y < top || p.X > right || p.Y > bottom {
			d.set(i, nil)
		}
	}
}

func (d *mapDoc) problems() []string {
	points := 0
	for _, o := range d.objects {
		if o != nil && o.Class() == "respawn_point" {
			points++
		}
	}
	if points == 0 {
		return []string{"There are no respawn points, tanks have nowhere to appear"}
	}
	return nil
}
