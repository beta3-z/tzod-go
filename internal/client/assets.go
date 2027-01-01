package client

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"io/fs"
	"math"
	"path"
	"strconv"
	"strings"

	"github.com/hajimehoshi/ebiten/v2"

	"tzod/internal/sim"
)

type sprite struct {
	sheet         *ebiten.Image
	frames        []*ebiten.Image
	width, height float32
	pivot         sim.Vec2
	leadChar      int
	rate, pause   float32
	rest          float32
	pulse         float32
	seated        float32
	barrels       float32
	nozzle        float32
	dome          *dome
	advances      []float32
	smooth        bool
	shadow        bool
}

type sprites map[string]*sprite

func (s sprites) get(name string) *sprite {
	if sp := s[name]; sp != nil {
		return sp
	}
	return s[""]
}

func (s sprites) letters(name, usual string) *sprite {
	if font := s[name]; font != nil {
		return font
	}
	return s.get(usual)
}

func (s sprites) small() *sprite { return s.letters("hud_small", "font_small") }

func (s sprites) text() *sprite { return s.letters("menu_text", "font_small") }

func (s sprites) title() *sprite { return s.letters("hud_title", "font_default") }

func loadSprites(data fs.FS) (sprites, error) {
	all, err := loadPictures(data, "sprites")
	if err != nil {
		return nil, err
	}
	all[""] = &sprite{frames: []*ebiten.Image{ebiten.NewImage(1, 1)}, width: 1, height: 1}
	return all, nil
}

func loadPictures(data fs.FS, root string) (sprites, error) {
	all := sprites{}
	err := fs.WalkDir(data, root, func(file string, d fs.DirEntry, err error) error {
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

		name := strings.TrimPrefix(strings.TrimSuffix(file, ".tga"), root+"/")
		meta, err := fs.ReadFile(data, path.Join(root, name+".lua"))
		if errors.Is(err, fs.ErrNotExist) {
			meta, err = fs.ReadFile(data, path.Join("sprites", name+".lua"))
		}
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		all[name] = cutSprite(img, parseMeta(string(meta)))
		return nil
	})
	return all, err
}

func parseMeta(text string) map[string]string {
	meta := map[string]string{}
	for line := range strings.SplitSeq(text, "\n") {
		if name, value, ok := strings.Cut(line, "="); ok {
			meta[strings.TrimSpace(name)] = strings.Trim(strings.TrimSpace(value), `'"`)
		}
	}
	return meta
}

func (s *sprite) frameAt(seconds, usualRate float64) int {
	rate := usualRate
	if s.rate > 0 {
		rate = float64(s.rate)
	}
	count := len(s.frames)
	cycle := float64(count)/rate + float64(s.pause)
	if frame := int(math.Mod(math.Abs(seconds), cycle) * rate); frame < count {
		return frame
	}
	return 0
}

func (s *sprite) scaleAt(seconds float64) float32 {
	const period = 1.2
	return 1 + s.pulse*float32(math.Sin(seconds*2*math.Pi/period))
}

func metaNumber(meta map[string]string, name string, def float32) float32 {
	if x, err := strconv.ParseFloat(meta[name], 32); err == nil && math.Abs(x) <= maxPictureSide {
		return float32(x)
	}
	return def
}

func frameGrid(meta map[string]string) (cols, rows int) {
	return max(1, int(metaNumber(meta, "xframes", 1))), max(1, int(metaNumber(meta, "yframes", 1)))
}

func cutSprite(img *ebiten.Image, meta map[string]string) *sprite {
	s := measured(img.Bounds().Size(), meta)
	s.sheet = img
	cols, rows := frameGrid(meta)
	size := img.Bounds().Size()
	w, h := float32(size.X)/float32(cols), float32(size.Y)/float32(rows)
	for y := range rows {
		for x := range cols {
			s.frames = append(s.frames, subImage(img, float32(x)*w, float32(y)*h, w, h))
		}
	}
	return s
}

func measured(size image.Point, meta map[string]string) *sprite {
	number := func(name string, def float32) float32 { return metaNumber(meta, name, def) }
	cols, rows := frameGrid(meta)
	w, h := float32(size.X)/float32(cols), float32(size.Y)/float32(rows)
	scaleX, scaleY := number("xscale", 1), number("yscale", 1)
	s := &sprite{
		width: w * scaleX, height: h * scaleY,
		pivot:    sim.Vec2{X: number("xpivot", w/2) * scaleX, Y: number("ypivot", h/2) * scaleY},
		leadChar: ' ', smooth: meta["magfilter"] == "true", shadow: meta["shadow"] == "true",
		rest: max(0, min(10, number("rest", 0))), rate: number("rate", 0), pause: max(0, number("pause", 0)), pulse: max(0, min(0.5, number("pulse", 0))),
		seated: max(0.2, min(2, number("seated", 1))), barrels: max(0, min(w*scaleX, number("barrels", 0))),
		nozzle: max(0, min(w*scaleX, number("nozzle", usualNozzle))),
	}
	if reach, size := number("dome", 0), number("comb", 0); reach >= 8 && reach <= 100 && size >= reach/10 && size <= reach {
		s.dome = newDome(reach, size)
	}
	for _, text := range strings.Fields(meta["advances"])[:min(cols*rows, len(strings.Fields(meta["advances"])))] {
		advance, err := strconv.ParseFloat(text, 32)
		if err != nil || !(advance >= 0 && advance <= float64(w)) {
			s.advances = nil
			break
		}
		s.advances = append(s.advances, float32(advance)*scaleX)
	}
	if c := meta["leadchar"]; c != "" {
		s.leadChar = int(c[0])
	}
	return s
}

var errTooLarge = fmt.Errorf("larger than %d pixels", maxPictureSide)

const headerOfTGA = 18

func sizeOfTGA(data []byte) (width, height int, err error) {
	if len(data) < headerOfTGA {
		return 0, 0, errors.New("too short")
	}
	kind, depth := data[2], data[16]/8
	width, height = int(data[12])|int(data[13])<<8, int(data[14])|int(data[15])<<8
	if kind != 2 && kind != 10 || depth != 3 && depth != 4 || width == 0 || height == 0 {
		return 0, 0, fmt.Errorf("unsupported format: type %d, %d bytes per pixel", kind, depth)
	}
	if width > maxPictureSide || height > maxPictureSide {
		return 0, 0, errTooLarge
	}
	return width, height, nil
}

func decodeTGA(data []byte) (width, height int, pixels []byte, err error) {
	width, height, err = sizeOfTGA(data)
	if err != nil {
		return 0, 0, nil, err
	}
	kind, depth := data[2], int(data[16])/8
	r := bytes.NewReader(data[min(len(data), headerOfTGA+int(data[0])):])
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
