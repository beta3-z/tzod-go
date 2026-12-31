package client

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"io/fs"
	"path"
	"slices"
	"strings"

	"github.com/hajimehoshi/ebiten/v2"
)

const (
	ownThemePrefix  = "own/"
	ownThemesFolder = "themes"
	maxPictureSide  = 2048
	maxPictureFile  = maxPictureSide*maxPictureSide*4 + 1024
	maxThemePixels  = 16 << 20
	maxThemeMeta    = 4096
)

func ownThemeFolder(id string) (string, bool) {
	name, own := strings.CutPrefix(id, ownThemePrefix)
	if !own || name == "" || strings.HasPrefix(name, ".") || strings.ContainsAny(name, `/\:`) || !fs.ValidPath(name) {
		return "", false
	}
	return path.Join(ownThemesFolder, name), true
}

func (a *assets) findOwnThemes() {
	a.ownThemes = nil
	if a.user == nil {
		return
	}
	entries, _ := fs.ReadDir(a.user, ownThemesFolder)
	for _, e := range entries {
		id := ownThemePrefix + e.Name()
		if _, ok := ownThemeFolder(id); ok && e.IsDir() {
			a.ownThemes = append(a.ownThemes, id)
		}
	}
	slices.SortFunc(a.ownThemes, func(x, y string) int {
		return cmp.Or(strings.Compare(strings.ToLower(x), strings.ToLower(y)), strings.Compare(x, y))
	})
}

func loadOwnPictures(user, data fs.FS, folder string, classic sprites) (sprites, []string, error) {
	if user == nil {
		return nil, nil, errors.New("there are no own themes here")
	}
	if _, err := fs.ReadDir(user, folder); err != nil {
		return nil, nil, err
	}
	frames := map[string]int{"wear": int(markKinds) * markLooks, "wear_dust": 1}
	for name, s := range classic {
		if name != "" {
			frames[name] = len(s.frames)
		}
	}
	own, problems, left := sprites{}, []string(nil), maxThemePixels
	names := make([]string, 0, len(frames))
	for name := range frames {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		s, err := loadOwnPicture(user, data, folder, name, frames[name], classic[name], &left)
		switch {
		case err != nil:
			problems = append(problems, name+": "+err.Error())
		case s != nil:
			own[name] = s
		}
	}
	return own, problems, nil
}

func loadOwnPicture(user, data fs.FS, folder, name string, frames int, usual *sprite, left *int) (*sprite, error) {
	file := path.Join(folder, name)
	decode := decodeTGA
	raw, err := readSmall(user, file+".tga", maxPictureFile)
	if errors.Is(err, fs.ErrNotExist) {
		decode = decodePNG
		raw, err = readSmall(user, file+".png", maxPictureFile)
	}
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	width, height, pixels, err := decode(raw)
	if err != nil {
		return nil, err
	}
	if width*height > *left {
		return nil, errors.New("the theme is too large")
	}
	text, err := readSmall(user, file+".lua", maxThemeMeta)
	if errors.Is(err, fs.ErrNotExist) {
		text, err = fs.ReadFile(data, path.Join("sprites", name+".lua"))
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	meta := parseMeta(string(text))
	cols, rows := frameGrid(meta)
	if cols > width || rows > height || cols*rows != frames {
		return nil, fmt.Errorf("%d x %d frames, want %d in all", cols, rows, frames)
	}
	img := ebiten.NewImage(width, height)
	img.WritePixels(pixels)
	s := cutSprite(img, meta)
	if err := s.fits(usual); err != nil {
		img.Deallocate()
		return nil, err
	}
	*left -= width * height
	return s, nil
}

func (s *sprite) fits(usual *sprite) error {
	if usual == nil {
		return nil
	}
	const most = 4
	near := func(x, y float32) bool { return x >= y/most && x <= y*most }
	if !near(s.width, usual.width) || !near(s.height, usual.height) {
		return fmt.Errorf("size %v x %v, usual %v x %v", s.width, s.height, usual.width, usual.height)
	}
	pixels, before := s.frames[0].Bounds().Size(), usual.frames[0].Bounds().Size()
	if pixels.X*most < before.X || pixels.Y*most < before.Y {
		return fmt.Errorf("%d x %d pixels, usual %d x %d", pixels.X, pixels.Y, before.X, before.Y)
	}
	if abs(s.pivot.X) > s.width*2 || abs(s.pivot.Y) > s.height*2 {
		return errors.New("the pivot is too far")
	}
	return nil
}

func readSmall(files fs.FS, name string, most int64) ([]byte, error) {
	info, err := fs.Stat(files, name)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > most {
		return nil, fmt.Errorf("%s is not a file of at most %d bytes", path.Base(name), most)
	}
	return fs.ReadFile(files, name)
}

func decodePNG(data []byte) (width, height int, pixels []byte, err error) {
	size, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return 0, 0, nil, err
	}
	if size.Width > maxPictureSide || size.Height > maxPictureSide {
		return 0, 0, nil, errTooLarge
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return 0, 0, nil, err
	}
	flat := image.NewRGBA(image.Rect(0, 0, size.Width, size.Height))
	draw.Draw(flat, flat.Rect, img, img.Bounds().Min, draw.Src)
	return size.Width, size.Height, flat.Pix, nil
}
