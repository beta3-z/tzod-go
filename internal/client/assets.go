// Package client is the graphical client of the game.
package client

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"strconv"
	"strings"

	"github.com/hajimehoshi/ebiten/v2"

	"tzod/internal/sim"
)

// sprite is an image cut into frames.
type sprite struct {
	frames        []*ebiten.Image
	width, height float32 // of a frame, as it is drawn
	pivot         sim.Vec2
	leadChar      int // the first character of a font
	smooth        bool
}

type sprites map[string]*sprite

// get returns a sprite, or an empty one if there is no such name.
func (s sprites) get(name string) *sprite {
	if sp := s[name]; sp != nil {
		return sp
	}
	return s[""]
}

func loadSprites(data fs.FS) (sprites, error) {
	blank := ebiten.NewImage(1, 1)
	all := sprites{"": {frames: []*ebiten.Image{blank}, width: 1, height: 1}}
	err := fs.WalkDir(data, "sprites", func(file string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || path.Ext(file) != ".tga" {
			return err
		}
		raw, err := fs.ReadFile(data, file)
		if err != nil {
			return err
		}
		width, height, pixels, err := decodeTGA(raw)
		if err != nil {
			return fmt.Errorf("%s: %w", file, err)
		}
		img := ebiten.NewImage(width, height)
		img.WritePixels(pixels)

		base := strings.TrimSuffix(file, ".tga")
		meta, err := fs.ReadFile(data, base+".lua")
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		all[strings.TrimPrefix(base, "sprites/")] = cutSprite(img, parseMeta(string(meta)))
		return nil
	})
	return all, err
}

// parseMeta reads "name = value" lines that describe a sprite.
func parseMeta(text string) map[string]string {
	meta := map[string]string{}
	for line := range strings.SplitSeq(text, "\n") {
		if name, value, ok := strings.Cut(line, "="); ok {
			meta[strings.TrimSpace(name)] = strings.Trim(strings.TrimSpace(value), `'"`)
		}
	}
	return meta
}

func cutSprite(img *ebiten.Image, meta map[string]string) *sprite {
	number := func(name string, def float32) float32 {
		if x, err := strconv.ParseFloat(meta[name], 32); err == nil {
			return float32(x)
		}
		return def
	}
	cols, rows := max(1, int(number("xframes", 1))), max(1, int(number("yframes", 1)))
	size := img.Bounds().Size()
	w, h := float32(size.X)/float32(cols), float32(size.Y)/float32(rows)
	scaleX, scaleY := number("xscale", 1), number("yscale", 1)
	s := &sprite{
		width: w * scaleX, height: h * scaleY,
		pivot:    sim.Vec2{X: number("xpivot", w/2) * scaleX, Y: number("ypivot", h/2) * scaleY},
		leadChar: ' ', smooth: meta["magfilter"] == "true",
	}
	if c := meta["leadchar"]; c != "" {
		s.leadChar = int(c[0])
	}
	for y := range rows {
		for x := range cols {
			s.frames = append(s.frames, subImage(img, float32(x)*w, float32(y)*h, w, h))
		}
	}
	return s
}

// decodeTGA returns RGBA pixels as they are in the file. The art is made for
// blending with premultiplied alpha, so colors may be brighter than alpha.
func decodeTGA(data []byte) (width, height int, pixels []byte, err error) {
	const headerSize = 18
	if len(data) < headerSize {
		return 0, 0, nil, errors.New("too short")
	}
	kind := data[2]
	width, height = int(data[12])|int(data[13])<<8, int(data[14])|int(data[15])<<8
	depth := int(data[16]) / 8
	if kind != 2 && kind != 10 || depth != 3 && depth != 4 || width == 0 || height == 0 {
		return 0, 0, nil, fmt.Errorf("unsupported format: type %d, %d bytes per pixel", kind, depth)
	}
	r := bytes.NewReader(data[min(len(data), headerSize+int(data[0])):])
	raw := make([]byte, width*height*depth)
	if kind == 2 {
		if n, _ := r.Read(raw); n < len(raw) {
			return 0, 0, nil, errors.New("not enough pixels")
		}
	} else if err := unpackRLE(r, raw, depth); err != nil {
		return 0, 0, nil, err
	}
	topDown := data[17]&0x20 != 0
	pixels = make([]byte, width*height*4)
	for y := range height {
		row := y
		if !topDown {
			row = height - 1 - y
		}
		for x := range width {
			src, dst := raw[(row*width+x)*depth:], pixels[(y*width+x)*4:]
			dst[0], dst[1], dst[2], dst[3] = src[2], src[1], src[0], 255
			if depth == 4 {
				dst[3] = src[3]
			}
		}
	}
	return width, height, pixels, nil
}

func unpackRLE(r *bytes.Reader, out []byte, depth int) error {
	for len(out) > 0 {
		head, err := r.ReadByte()
		if err != nil {
			return err
		}
		n := min((int(head&0x7f)+1)*depth, len(out))
		if head&0x80 == 0 {
			if got, _ := r.Read(out[:n]); got < n {
				return errors.New("not enough pixels")
			}
		} else {
			if got, _ := r.Read(out[:depth]); got < depth {
				return errors.New("not enough pixels")
			}
			for i := depth; i < n; i++ {
				out[i] = out[i-depth]
			}
		}
		out = out[n:]
	}
	return nil
}
