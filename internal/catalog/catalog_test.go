package catalog

import (
	"os"
	"slices"
	"testing"
	"testing/fstest"
)

func TestAllMapsOfTheGame(t *testing.T) {
	files, err := os.ReadDir("../../data/maps")
	if err != nil {
		t.Fatal(err)
	}
	maps, refused, err := All(os.DirFS("../../data"))
	if err != nil || refused != nil {
		t.Fatal(err, refused)
	}
	if len(maps) != len(files) {
		t.Errorf("%d maps of %d files", len(maps), len(files))
	}
	for _, m := range maps {
		if len(m.Packed) == 0 || m.Parsed == nil || m.Hash == [32]byte{} {
			t.Errorf("%s is not ready", m.Name)
		}
	}
}

func TestBrokenMapsAreLeftOut(t *testing.T) {
	good, err := os.ReadFile("../../data/maps/dm1.tzod")
	if err != nil {
		t.Fatal(err)
	}
	files := fstest.MapFS{
		"maps/b.tzod":      {Data: good},
		"maps/A.tzod":      {Data: good},
		"maps/broken.tzod": {Data: good[:100]},
		"maps/note.txt":    {Data: good},
		"secret.tzod":      {Data: good},
	}
	maps, refused, err := All(files)
	if err != nil || refused == nil {
		t.Errorf("got %v, %v", refused, err)
	}
	if !slices.EqualFunc(maps, []string{"A", "b"}, func(m Map, name string) bool { return m.Name == name }) {
		t.Errorf("%d maps", len(maps))
	}
	if _, _, err := All(fstest.MapFS{}); err == nil {
		t.Error("a game without maps")
	}
}
