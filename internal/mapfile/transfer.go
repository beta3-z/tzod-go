package mapfile

import (
	"bytes"
	"compress/flate"
	"errors"
	"fmt"
	"io"
	"math"
)

// Limits of maps that travel over the network. The largest map that the editor
// can fill with walls and woods fits in. A map is received from a stranger, so
// everything is checked before the map is used.
const (
	maxFile    = 4 << 20   // bytes
	MaxPacked  = 512 << 10 // bytes after the compression
	maxObjects = 150_000
	maxStack   = 64 // objects on one block
	maxSide    = 512
	blockSize  = 32
)

var errTooLarge = errors.New("the map is too large to send")

// Pack compresses a map file to send it.
func Pack(data []byte) ([]byte, error) {
	if err := check(data); err != nil {
		return nil, err
	}
	var out bytes.Buffer
	w, err := flate.NewWriter(&out, flate.DefaultCompression)
	if err != nil {
		return nil, err
	}
	if _, err := w.Write(data); err != nil {
		return nil, err
	}
	if err := w.Close(); err != nil {
		return nil, err
	}
	if out.Len() > MaxPacked {
		return nil, errTooLarge
	}
	return out.Bytes(), nil
}

// Unpack returns the file made by Pack. It never uses much memory or time,
// whatever it is given.
func Unpack(packed []byte) ([]byte, error) {
	if len(packed) > MaxPacked {
		return nil, errTooLarge
	}
	r := flate.NewReader(bytes.NewReader(packed))
	data, err := io.ReadAll(io.LimitReader(r, maxFile+1))
	if err != nil {
		return nil, fmt.Errorf("damaged map: %w", err)
	}
	if err := check(data); err != nil {
		return nil, err
	}
	return data, nil
}

func check(data []byte) error {
	if len(data) > maxFile {
		return errTooLarge
	}
	m, err := Parse(data)
	if err != nil {
		return err
	}
	width, _ := m.Int("width")
	height, _ := m.Int("height")
	if min(width, height) < 1 || max(width, height) > maxSide {
		return fmt.Errorf("unsupported map size %dx%d", width, height)
	}
	if len(m.Objects) > maxObjects {
		return errTooLarge
	}
	left, _ := m.Int("west_bound")
	top, _ := m.Int("north_bound")
	// Objects outside are counted at the edge, the game keeps them there too.
	block := func(x float32, from, size int) int {
		at := math.Floor(float64(x)/blockSize) - float64(from)
		if !(at > 0) { // or it is not a number
			return 0
		}
		return int(min(at, float64(size-1)))
	}
	stacks := map[[2]int]int{}
	for _, o := range m.Objects {
		at := [2]int{block(o.Float("x", 0), left, width), block(o.Float("y", 0), top, height)}
		if stacks[at]++; stacks[at] > maxStack {
			return errors.New("the map has too many objects in one place")
		}
	}
	return nil
}
