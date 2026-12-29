package mapfile

import (
	"os"
	"path/filepath"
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
	})
}
