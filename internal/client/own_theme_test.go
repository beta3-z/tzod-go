package client

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"io/fs"
	"path"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/hajimehoshi/ebiten/v2"
)

func picturePNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	img.Set(0, 0, color.NRGBA{200, 100, 50, 128})
	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func largeHeader(w, h int) []byte {
	return []byte{2: 10, 12: byte(w), 13: byte(w >> 8), 14: byte(h), 15: byte(h >> 8), 16: 32, 17: 8}
}

func appWithThemes(t *testing.T, files fstest.MapFS) *app {
	a := newVisitor(t).a
	a.assets.classic, a.assets.theme = a.assets.sprites, classicTheme
	a.assets.user = files
	return a
}

func TestOwnThemeReplacesPictures(t *testing.T) {
	a := appWithThemes(t, fstest.MapFS{
		"themes/mine/crate01.png":   {Data: picturePNG(t, 64, 64)},
		"themes/mine/crate01.lua":   {Data: []byte("xscale = 0.5\nyscale = 0.5\n")},
		"themes/mine/skin/blue.png": {Data: picturePNG(t, 64, 64)},
		"themes/.hidden/a.png":      {Data: nil},
		"themes/readme.txt":         {Data: nil},
	})
	a.assets.findOwnThemes()
	if want := []string{"own/mine"}; !slices.Equal(a.assets.ownThemes, want) {
		t.Fatalf("found %v", a.assets.ownThemes)
	}
	a.chooseTheme("own/mine")
	crate, classic := a.assets.sprites["crate01"], a.assets.classic
	if a.set.Theme != "own/mine" || len(a.assets.themeProblems) != 0 {
		t.Fatalf("theme %q, %v", a.set.Theme, a.assets.themeProblems)
	}
	if crate == classic["crate01"] || crate.width != 32 || crate.pivot.X != 16 {
		t.Errorf("the crate is %v wide, its pivot is %v", crate.width, crate.pivot)
	}
	if a.assets.sprites["skin/blue"] == classic["skin/blue"] || a.assets.sprites["skin/red"] != classic["skin/red"] {
		t.Error("wrong tanks are replaced")
	}
	a.chooseTheme("own/mine")
	if a.assets.sprites["crate01"] == crate {
		t.Error("one more click does not read the pictures again")
	}
}

func TestMistakesOfOwnThemeAreClassic(t *testing.T) {
	a := appWithThemes(t, fstest.MapFS{
		"themes/bad/crate01.png":     {Data: []byte("not a picture")},
		"themes/bad/crate02.tga":     {Data: largeHeader(65535, 65535)},
		"themes/bad/brick_wall.png":  {Data: picturePNG(t, 128, 64)},
		"themes/bad/brick_wall.lua":  {Data: []byte("xframes = 1000000000\nyframes = 1e30\n")},
		"themes/bad/background.png":  {Data: picturePNG(t, 1, 1)},
		"themes/bad/background.lua":  {Data: []byte("xscale = 256\nyscale = 256\n")},
		"themes/bad/skin/blue.png":   {Data: picturePNG(t, 64, 64)},
		"themes/bad/skin/blue.lua":   {Data: []byte("xscale = NaN\nyscale = 100\n")},
		"themes/bad/skin/red.png":    {Data: picturePNG(t, 3000, 1)},
		"themes/bad/skin/yellow.png": {Data: picturePNG(t, 64, 64)},
		"themes/bad/skin/yellow.lua": {Data: bytes.Repeat([]byte("a"), maxThemeMeta+1)},
		"themes/bad/wood.png/x":      {Data: nil},
		"themes/bad/weap_ram.png":    {Data: picturePNG(t, 56, 40)},
	})
	a.chooseTheme("own/bad")
	if len(a.assets.themeProblems) != 8 {
		t.Errorf("%d problems: %v", len(a.assets.themeProblems), a.assets.themeProblems)
	}
	for name, s := range a.assets.sprites {
		if (s == a.assets.classic[name]) == (name == "weap_ram") {
			t.Errorf("%s: a wrong picture", name)
		}
	}
}

func TestOwnThemeHasLimitOfPixels(t *testing.T) {
	files, large := fstest.MapFS{}, picturePNG(t, maxPictureSide, maxPictureSide)
	names := []string{"weap_ram", "weap_bfg", "weap_ac", "weap_gauss", "weap_cannon"}
	for _, name := range names {
		files["themes/large/"+name+".png"] = &fstest.MapFile{Data: large}
		files["themes/large/"+name+".lua"] = &fstest.MapFile{Data: []byte("xscale = 0.02\nyscale = 0.02\n")}
	}
	a := appWithThemes(t, files)
	a.chooseTheme("own/large")
	if p := a.assets.themeProblems; len(p) != 1 || !strings.Contains(p[0], "too large") {
		t.Errorf("problems: %v", p)
	}
}

func TestPicturesAreCheckedBeforeDecoding(t *testing.T) {
	usual := &sprite{frames: []*ebiten.Image{ebiten.NewImage(32, 32)}, width: 32, height: 32}
	broken := picturePNG(t, 64, 64)[:60]
	for _, x := range []struct {
		name, meta, want string
		left, kept       int
	}{
		{"wrong frames", "xframes = 3\n", "frames", 1 << 20, 1 << 20},
		{"wrong size", "xscale = 100\n", "usual", 1 << 20, 1 << 20},
		{"no room", "", "too large", 100, 100},
		{"broken pixels", "", "png", 1 << 20, 1<<20 - 64*64},
	} {
		files, left := fstest.MapFS{"a/b.png": {Data: broken}, "a/b.lua": {Data: []byte(x.meta)}}, x.left
		_, err := loadOwnPicture(files, testData, "a", "b", 1, usual, &left)
		if err == nil || !strings.Contains(err.Error(), x.want) || left != x.kept {
			t.Errorf("%s: %v, %d pixels are left, want %d", x.name, err, left, x.kept)
		}
	}
}

func TestLostOwnThemeIsReplaced(t *testing.T) {
	a := appWithThemes(t, fstest.MapFS{})
	a.assets.theme = ""
	a.set.Theme = "own/lost"
	a.applySettings()
	if a.set.Theme != usualTheme || a.assets.theme != usualTheme {
		t.Errorf("theme %q in the settings, %q in the game", a.set.Theme, a.assets.theme)
	}
}

func TestNamesOfOwnThemes(t *testing.T) {
	for id, want := range map[string]bool{
		"own/mine": true, "own/Моя тема": true, "own/": false, "own/..": false, "own/../maps": false, "own/a/b": false,
		`own/a\b`: false, "own/C:": false, "mine": false,
	} {
		if knownTheme(id) != want {
			t.Errorf("%q is accepted: %v", id, !want)
		}
	}
}

func TestThemesOfTheGameAreGoodOwnThemes(t *testing.T) {
	classic := must(loadSprites(testData))
	for _, theme := range themes[1:] {
		folder := path.Join("themes", theme.name)
		own, problems, err := loadOwnPictures(testData, testData, folder, classic)
		if err != nil || len(problems) != 0 {
			t.Errorf("%s: %v, %v", theme.name, problems, err)
		}
		files := must(fs.Glob(testData, folder+"/*.tga"))
		if skins := must(fs.Glob(testData, folder+"/skin/*.tga")); len(own) != len(files)+len(skins) {
			t.Errorf("%s: %d pictures of %d", theme.name, len(own), len(files)+len(skins))
		}
	}
}
