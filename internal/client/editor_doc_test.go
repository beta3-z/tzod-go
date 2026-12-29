package client

import (
	"io/fs"
	"math/rand/v2"
	"slices"
	"testing"

	"tzod/internal/mapfile"
	"tzod/internal/sim"
)

func countOf(d *mapDoc, class string) int {
	n := 0
	for _, o := range d.objects {
		if o != nil && o.Class() == class {
			n++
		}
	}
	return n
}

func TestPlaceAndErase(t *testing.T) {
	d := newDoc(emptyMap(20, 10, true))
	if n := countOf(d, "wall_concrete"); n != 56 {
		t.Fatalf("%d walls around, want 56", n)
	}
	brush := func(name string) mapfile.Object { return classOf(name).brush() }
	p := sim.Vec2{X: 100, Y: 100}
	i := d.place(brush("wall_brick"), p)
	if got := position(*d.objects[i]); got != (sim.Vec2{X: 112, Y: 112}) {
		t.Errorf("the wall is at %v", got)
	}
	if d.place(brush("wall_brick"), p) != i {
		t.Error("the same wall is placed twice")
	}
	j := d.place(brush("wall_concrete"), p)
	if d.objects[i] != nil || d.find(p) != j {
		t.Error("the wall is not replaced")
	}
	for name, ok := range map[string]bool{"weap_bfg": false, "respawn_point": false, "turret_cannon": true, "wood": true, "trigger": true, "spotlight": true} {
		c := classOf(name)
		if _, got := d.conflicts(c, c.snap(p)); got != ok {
			t.Errorf("%s over a wall: %v, want %v", name, got, ok)
		}
	}
	q := sim.Vec2{X: 320, Y: 160}
	d.place(brush("turret_cannon"), q)
	if d.place(brush("wall_brick"), q.Add(sim.Vec2{X: 10, Y: 10})) >= 0 {
		t.Error("a wall is placed over a turret")
	}
	if d.place(brush("wall_brick"), sim.Vec2{X: -50, Y: 5}) >= 0 {
		t.Error("a wall is placed outside")
	}
	d.place(brush("wood"), p)
	if o := d.objects[d.find(p)]; o.Class() != "wood" {
		t.Errorf("found %s, want the wood on the top", o.Class())
	}
}

func TestClicksTurnObjects(t *testing.T) {
	for name, clicks := range map[string]int{"wall_brick": 5, "respawn_point": 8, "turret_cannon": 16, "turret_gauss": 4} {
		c := classOf(name)
		first := c.brush()
		o, seen := first, 0
		for range clicks {
			if o = c.turned(o); !o.Equal(first) {
				seen++
			}
		}
		if !o.Equal(first) || seen != clicks-1 {
			t.Errorf("%s: %d different of %d, the last one is the first: %v", name, seen, clicks, o.Equal(first))
		}
	}
}

// TestUndoRestoresMap makes many random changes and takes all of them back.
func TestUndoRestoresMap(t *testing.T) {
	data, err := fs.ReadFile(testData, "maps/dm1.tzod")
	if err != nil {
		t.Fatal(err)
	}
	m, err := mapfile.Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	d := newDoc(m)
	shown := map[int]*mapfile.Object{}
	for i, o := range d.objects {
		shown[i] = o
	}
	d.show = func(i int, o *mapfile.Object) { shown[i] = o }
	rnd := rand.New(rand.NewPCG(1, 2))
	var states [][]mapfile.Object
	for range 300 {
		states = append(states, d.file().Objects)
		for range 1 + rnd.IntN(4) {
			p := sim.Vec2{X: rnd.Float32() * 2000, Y: rnd.Float32() * 1500}
			switch i := d.find(p); {
			case i >= 0 && rnd.IntN(2) == 0:
				d.set(i, nil)
			case i >= 0:
				o := classOf(d.objects[i].Class()).turned(*d.objects[i])
				d.set(i, &o)
			default:
				d.place(mapClasses[rnd.IntN(len(mapClasses))].brush(), p)
			}
		}
		if rnd.IntN(20) == 0 {
			attrs := map[string]mapfile.Value{"width": mapfile.Int(20 + rnd.IntN(60)), "height": mapfile.Int(20 + rnd.IntN(60))}
			d.resize(attrs)
		}
		d.commit()
	}
	last := d.file()
	same := func(a, b []mapfile.Object) bool { return slices.EqualFunc(a, b, mapfile.Object.Equal) }
	for len(d.undo) > 0 {
		d.goBack()
	}
	if out, err := d.file().Encode(); err != nil || string(out) != string(data) || d.changed() {
		t.Errorf("the first state differs from the file, error %v, changed %v", err, d.changed())
	}
	for len(d.redo) > 0 {
		d.goForward()
	}
	if !same(d.file().Objects, last.Objects) || !d.changed() {
		t.Error("the last state is not restored")
	}
	for i, o := range d.objects {
		if shown[i] != o {
			t.Fatalf("object %d is not shown as it is", i)
		}
	}
}

// TestBrushesArePlayable builds a world with every object of the palette.
func TestBrushesArePlayable(t *testing.T) {
	d := newDoc(emptyMap(60, 40, true))
	for i, c := range mapClasses {
		p := sim.Vec2{X: 200 + float32(i%8)*200, Y: 200 + float32(i/8)*200}
		if d.place(c.brush(), p) < 0 {
			t.Errorf("no room for %s", c.name)
		}
	}
	if len(d.problems()) != 0 {
		t.Error(d.problems())
	}
	data, err := d.file().Encode()
	if err != nil {
		t.Fatal(err)
	}
	m, err := mapfile.Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	w, err := sim.NewWorld(m, 1)
	if err != nil {
		t.Fatal(err)
	}
	if n := len(w.Pickups()); n != 15 {
		t.Errorf("%d items, want 15", n)
	}
	if n := len(w.Turrets()); n != 4 {
		t.Errorf("%d turrets, want 4", n)
	}
	w.AddPlayer("p", "", "", 0)
	for range 300 {
		w.Step()
	}
	if w.Players()[0].Tank() == nil {
		t.Error("the tank has not appeared")
	}
}
