package mapfile

import (
	"bytes"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func mapFiles(t testing.TB) []string {
	t.Helper()
	files, err := filepath.Glob("../../data/maps/*.tzod")
	if err != nil || len(files) == 0 {
		t.Fatalf("no maps found: %v", err)
	}
	return files
}

func TestParseAllMaps(t *testing.T) {
	total := map[string]int{}
	files := mapFiles(t)
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		m, err := Parse(data)
		if err != nil {
			t.Errorf("%s: %v", f, err)
			continue
		}
		for _, o := range m.Objects {
			total[o.Class()]++
		}
	}
	// Counted by an independent parser.
	want := map[string]int{"wall_concrete": 34061, "wall_brick": 9797, "water": 6185, "crate": 233, "respawn_point": 561}
	if len(files) != 70 {
		t.Errorf("got %d maps, want 70", len(files))
	}
	for class, n := range want {
		if total[class] != n {
			t.Errorf("%s: got %d objects, want %d", class, total[class], n)
		}
	}
}

func FuzzParse(f *testing.F) {
	data, err := os.ReadFile("../../data/maps/dm1.tzod")
	if err != nil {
		f.Fatal(err)
	}
	f.Add(data)
	f.Add(data[:700])
	f.Fuzz(func(t *testing.T, data []byte) {
		m, err := Parse(data)
		if err != nil {
			return
		}
		for _, o := range m.Objects {
			o.Float("x", 0)
			o.String("name")
		}
		out, err := m.Encode()
		if err != nil {
			t.Fatal(err)
		}
		again, err := Parse(out)
		if err != nil || len(again.Objects) != len(m.Objects) || len(again.Attrs) != len(m.Attrs) {
			t.Fatalf("cannot read what is written: %v", err)
		}
	})
}

// TestEncodeKeepsEverything writes all known maps and reads them again.
func TestEncodeKeepsEverything(t *testing.T) {
	files, _ := filepath.Glob("../../data/campaign/*/maps/*.map")
	same := 0
	files = append(files, mapFiles(t)...)
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		m, err := Parse(data)
		if err != nil {
			t.Fatal(err)
		}
		out, err := m.Encode()
		if err != nil {
			t.Fatal(err)
		}
		again, err := Parse(out)
		if err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		if !maps.Equal(m.Attrs, again.Attrs) || !slices.EqualFunc(m.Objects, again.Objects, Object.Equal) {
			t.Errorf("%s has changed", f)
		}
		if bytes.Equal(out, data) {
			same++
		}
	}
	t.Logf("%d of %d files are the same byte by byte", same, len(files))
	if same < len(files)/2 {
		t.Error("the format differs from the original")
	}
}

func TestWithDoesNotTouchOthers(t *testing.T) {
	a := NewObject("wall_brick").With("x", Float(1)).With("corner", Int(2))
	b := a.With("x", Float(5))
	c := a.With("name", Text("w"))
	d := a.With("corner", Text("odd"))
	if a.Float("x", 0) != 1 || b.Float("x", 0) != 5 || b.Int("corner", 0) != 2 || a.String("name") != "" || c.String("name") != "w" || a.Int("corner", 0) != 2 || d.String("corner") != "odd" {
		t.Errorf("a %+v, b %+v, c %+v, d %+v", a, b, c, d)
	}
	m := &Map{Attrs: map[string]Value{"width": Int(3)}, Objects: []Object{a, b, c, d}}
	data, err := m.Encode()
	if err != nil {
		t.Fatal(err)
	}
	again, err := Parse(data)
	if err != nil || !slices.EqualFunc(m.Objects, again.Objects, Object.Equal) {
		t.Errorf("got %+v, %v", again, err)
	}
	m.Attrs["desc"] = Text(strings.Repeat("x", 70000))
	if _, err := m.Encode(); err == nil {
		t.Error("a very long text is written")
	}
}
