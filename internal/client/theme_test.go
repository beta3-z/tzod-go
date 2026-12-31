package client

import (
	"errors"
	"io/fs"
	"path"
	"strings"
	"testing"

	"github.com/hajimehoshi/ebiten/v2"

	"tzod/internal/sim"
)

func TestThemesFitTheClassicPictures(t *testing.T) {
	classic := must(loadSprites(testData))
	for _, theme := range themes[1:] {
		own, err := loadPictures(testData, "themes/"+theme.name)
		if err != nil {
			t.Fatal(err)
		}
		for name, s := range own {
			if name == "wear" || name == "wear_dust" {
				continue
			}
			old := classic[name]
			if old == nil {
				t.Errorf("%s: %s replaces nothing", theme.name, name)
				continue
			}
			if len(s.frames) != len(old.frames) {
				t.Errorf("%s: %s has %d frames, want %d", theme.name, name, len(s.frames), len(old.frames))
			}
		}
		for name, s := range classic {
			if strings.HasPrefix(name, "skin/") && len(s.frames) == 1 && own[name] == nil {
				t.Errorf("%s has no %s", theme.name, name)
			}
		}
		if marks := own["wear"]; marks == nil || len(marks.frames) != int(markKinds)*markLooks || own["wear_dust"] == nil {
			t.Errorf("%s has no marks of damage", theme.name)
		}
	}
	entries := must(fs.ReadDir(testData, "themes"))
	if len(entries) != len(themes)-1 {
		t.Errorf("%d folders of themes, %d themes in the settings", len(entries), len(themes))
	}
	for _, e := range entries {
		if !knownTheme(e.Name()) {
			t.Errorf("theme %s cannot be chosen", e.Name())
		}
	}
}

type withoutPicture struct {
	fs.FS
	name string
}

func (w withoutPicture) Open(name string) (fs.File, error) {
	if name == w.name {
		return nil, fs.ErrNotExist
	}
	return w.FS.Open(name)
}

func (w withoutPicture) ReadDir(name string) ([]fs.DirEntry, error) {
	list, err := fs.ReadDir(w.FS, name)
	var kept []fs.DirEntry
	for _, e := range list {
		if path.Join(name, e.Name()) != w.name {
			kept = append(kept, e)
		}
	}
	return kept, err
}

func TestMissingPicturesAreClassic(t *testing.T) {
	a := silent()
	a.data = withoutPicture{testData, "themes/toys/brick_wall.tga"}
	a.classic = must(loadSprites(testData))
	a.sprites, a.theme = a.classic, classicTheme
	a.useTheme("toys")
	if a.sprites["brick_wall"] != a.classic["brick_wall"] || a.sprites["crate01"] == a.classic["crate01"] {
		t.Error("a missing picture is not the classic one")
	}
	if a.classic["wear"] != nil {
		t.Error("a theme changed the classic pictures")
	}
	a.useTheme(classicTheme)
	if a.sprites["crate01"] != a.classic["crate01"] {
		t.Error("the classic look is not back")
	}
}

func TestBrokenThemeIsNotChosen(t *testing.T) {
	v := newVisitor(t)
	a := v.a
	a.assets.classic, a.assets.theme = a.assets.sprites, classicTheme
	choose := func(theme string) {
		a.set.Theme = theme
		a.applySettings()
	}
	choose("toys")
	toys := a.assets.sprites["crate01"]
	a.assets.data = withoutPicture{testData, "themes/paper"}
	choose("paper")
	if a.set.Theme != "toys" || a.assets.theme != "toys" || a.assets.sprites["crate01"] != toys {
		t.Errorf("after an error the settings have %q, the game has %q", a.set.Theme, a.assets.theme)
	}
	a.assets.data = testData
	choose("paper")
	if a.set.Theme != "paper" || a.assets.theme != "paper" || a.assets.sprites["crate01"] == toys {
		t.Errorf("the second try gives %q, the game has %q", a.set.Theme, a.assets.theme)
	}
}

func TestOnlyThemesHaveShadowsOfText(t *testing.T) {
	classic := must(loadSprites(testData))
	for _, theme := range themes {
		font := must(loadTheme(testData, classic, theme.name)).get("font_small")
		if font.shadow != (theme.name != classicTheme) {
			t.Errorf("%s: shadow is %v", theme.name, font.shadow)
		}
	}
}

func TestUnknownThemeIsTheUsualOne(t *testing.T) {
	for data, want := range map[string]string{
		`{}`: usualTheme, `{"theme":"../../maps"}`: usualTheme, `{"theme":"classic"}`: classicTheme, `{"theme":"paper"}`: "paper",
	} {
		if s, err := parseSettings([]byte(data)); err != nil || s.Theme != want {
			t.Errorf("%s: theme %q, %v", data, s.Theme, err)
		}
	}
}

func hurtTank(part float32) sim.BodyState {
	return sim.BodyState{ID: 7, Kind: sim.KindTank, Dir: sim.Vec2{Y: 1}, Health: 100 * (1 - part), HealthMax: 100}
}

func TestMarksAreWhereTheHitCameFrom(t *testing.T) {
	for _, blast := range []bool{false, true} {
		var w wear
		w.follow(hurtTank(0.3), &strike{pos: sim.Vec2{Y: 40}, blast: blast})
		if len(w.marks) != 6 {
			t.Fatalf("%d marks", len(w.marks))
		}
		for _, m := range w.marks {
			if m.at.X <= 0 {
				t.Errorf("blast %v: a mark at %v, the hit came from the front", blast, m.at)
			}
		}
	}
}

func TestMarksFollowHealth(t *testing.T) {
	var a, b wear
	for _, w := range []*wear{&a, &b} {
		w.follow(hurtTank(0.2), nil)
		w.follow(hurtTank(0.8), nil)
	}
	if len(a.marks) != 16 || a.marks[0] == b.marks[0] {
		t.Errorf("%d marks, tanks are the same: %v", len(a.marks), a.marks[0] == b.marks[0])
	}
	a.follow(hurtTank(0.5), nil)
	if len(a.marks) != 10 {
		t.Errorf("%d marks after a repair", len(a.marks))
	}
	a.follow(hurtTank(0), nil)
	if len(a.marks) != 0 || a.hurt != 0 {
		t.Errorf("%d marks on a new tank", len(a.marks))
	}
}

func TestStrikeOfTheTankIsFound(t *testing.T) {
	g := &game{clock: 10}
	tank := hurtTank(0)
	g.noteStrike(sim.Event{Type: sim.EventHit, Body: 8, Pos: sim.Vec2{X: 5}})
	if g.strikeOn(tank) != nil {
		t.Error("a hit of another tank is taken")
	}
	g.noteStrike(sim.Event{Type: sim.EventExplosion, Pos: sim.Vec2{X: 60}})
	g.noteStrike(sim.Event{Type: sim.EventExplosion, Pos: sim.Vec2{X: 900}})
	if s := g.strikeOn(tank); s == nil || s.pos.X != 60 {
		t.Errorf("the explosion is %v", s)
	}
	g.noteStrike(sim.Event{Type: sim.EventHit, Body: 7, Pos: sim.Vec2{X: 17}})
	if s := g.strikeOn(tank); s == nil || s.blast {
		t.Errorf("the hit is %v", s)
	}
	g.clock = 11
	g.noteStrike(sim.Event{Type: sim.EventShoot})
	if g.strikeOn(tank) != nil {
		t.Error("an old hit is remembered")
	}
}

func TestDecodeThemeImages(t *testing.T) {
	for _, theme := range themes[1:] {
		files := must(fs.Glob(testData, "themes/"+theme.name+"/*.tga"))
		if len(files) < 40 {
			t.Errorf("%s has %d pictures", theme.name, len(files))
		}
		for _, file := range files {
			if w, h, pixels, err := decodeTGA(must(fs.ReadFile(testData, file))); err != nil || len(pixels) != w*h*4 {
				t.Error(errors.Join(errors.New(file), err))
			}
		}
	}
}

func TestPauseBetweenAnimations(t *testing.T) {
	s := &sprite{frames: make([]*ebiten.Image, 16), rate: 20, pause: 3}
	for at, want := range map[float64]int{0: 0, 0.12: 2, 0.78: 15, 0.85: 0, 3.7: 0, 3.92: 2, -0.12: 2} {
		if got := s.frameAt(at, animationRate); got != want {
			t.Errorf("%v s: frame %d, want %d", at, got, want)
		}
	}
	usual := &sprite{frames: make([]*ebiten.Image, 16)}
	if got := usual.frameAt(1.01, animationRate); got != 14 {
		t.Errorf("the usual animation is at frame %d", got)
	}
}

func TestRepairPulsesInAllThemes(t *testing.T) {
	classic := must(loadSprites(testData))
	for _, theme := range themes {
		s := must(loadTheme(testData, classic, theme.name)).get("pu_health")
		least, most := float32(1), float32(1)
		for i := range 120 {
			k := s.scaleAt(float64(i) / 60)
			least, most = min(least, k), max(most, k)
		}
		if least < 0.8 || least > 0.95 || most < 1.05 || most > 1.2 {
			t.Errorf("%s: size from %v to %v", theme.name, least, most)
		}
	}
	if k := classic.get("crate01").scaleAt(0.3); k != 1 {
		t.Errorf("a crate has size %v", k)
	}
}

func TestThemesDrawEverythingSeenInBattle(t *testing.T) {
	classic := must(loadSprites(testData))
	shared := map[string]bool{
		"": true, "concrete_wall1": true, "concrete_wall2": true, "concrete_wall3": true, "cursor": true, "dotted_line": true,
		"editor_respawn": true, "editor_trigger": true, "grid": true, "gui_logos": true, "gui_splash": true,
		"indicator_crosshair1": true, "indicator_crosshair2": true, "particle_white": true, "projectile_bullet": true,
		"shine": true, "wood_shadow": true, "skin/yellow_move": true,
	}
	for _, theme := range themes[1:] {
		own := must(loadPictures(testData, "themes/"+theme.name))
		for name := range classic {
			if own[name] == nil && !shared[name] && !strings.HasPrefix(name, "ui/") && !strings.HasPrefix(name, "user/") {
				t.Errorf("%s has no %s", theme.name, name)
			}
		}
	}
}
