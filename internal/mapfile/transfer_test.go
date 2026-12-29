package mapfile

import (
	"bytes"
	"compress/flate"
	"math"
	"os"
	"testing"
)

func pack(t *testing.T, data []byte) []byte {
	t.Helper()
	var out bytes.Buffer
	w, err := flate.NewWriter(&out, flate.BestCompression)
	if err != nil {
		t.Fatal(err)
	}
	w.Write(data)
	w.Close()
	return out.Bytes()
}

func TestAllMapsCanBeSent(t *testing.T) {
	for _, f := range mapFiles(t) {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		packed, err := Pack(data)
		if err != nil {
			t.Errorf("%s: %v", f, err)
			continue
		}
		if again, err := Unpack(packed); err != nil || !bytes.Equal(again, data) {
			t.Errorf("%s has changed, %v", f, err)
		}
	}
}

func encoded(t *testing.T, side int, objects ...Object) []byte {
	t.Helper()
	m := &Map{Attrs: map[string]Value{"width": Int(side), "height": Int(side)}, Objects: objects}
	data, err := m.Encode()
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestHostileMapsAreRefused(t *testing.T) {
	pile := func(x float32) []Object {
		list := make([]Object, maxStack+1)
		for i := range list {
			list[i] = NewObject("wall_brick").With("x", Float(x*float32(i+1))).With("y", Float(0))
		}
		return list
	}
	good := encoded(t, 10, NewObject("wall_brick"))
	if _, err := Unpack(pack(t, good)); err != nil {
		t.Fatal(err)
	}
	for name, packed := range map[string][]byte{
		"nothing":        nil,
		"garbage":        []byte("this is not a map"),
		"not a map":      pack(t, []byte("this is not a map")),
		"cut":            pack(t, good)[:20],
		"bomb":           pack(t, make([]byte, 200<<20)),
		"long":           make([]byte, MaxPacked+1),
		"no size":        pack(t, encoded(t, 0)),
		"huge":           pack(t, encoded(t, math.MaxInt32)),
		"many objects":   pack(t, encoded(t, 512, spread(maxObjects+1)...)),
		"pile":           pack(t, encoded(t, 10, pile(0)...)),
		"pile outside":   pack(t, encoded(t, 10, pile(-1e6)...)),
		"pile of NaN":    pack(t, encoded(t, 10, pile(float32(math.NaN()))...)),
		"pile far right": pack(t, encoded(t, 10, pile(float32(math.Inf(1)))...)),
	} {
		if _, err := Unpack(packed); err == nil {
			t.Errorf("%s is accepted", name)
		}
	}
}

// spread spreads objects evenly.
func spread(n int) []Object {
	list := make([]Object, n)
	for i := range list {
		list[i] = NewObject("wood").With("x", Float(float32(i%512*blockSize))).With("y", Float(float32(i/512*blockSize)))
	}
	return list
}

func FuzzUnpack(f *testing.F) {
	data, err := os.ReadFile("../../data/maps/dm1.tzod")
	if err != nil {
		f.Fatal(err)
	}
	packed, err := Pack(data)
	if err != nil {
		f.Fatal(err)
	}
	f.Add(packed)
	f.Fuzz(func(t *testing.T, packed []byte) {
		data, err := Unpack(packed)
		if err != nil {
			return
		}
		if _, err := Pack(data); err != nil {
			t.Errorf("a received map cannot be sent: %v", err)
		}
	})
}
