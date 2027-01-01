package client

import (
	"errors"
	"io/fs"
	"path"
	"slices"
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
			if frames, extra := themeExtras[name]; extra {
				if len(s.frames) != frames {
					t.Errorf("%s: %s has %d frames, want %d", theme.name, name, len(s.frames), frames)
				}
				continue
			}
			if base, lit := strings.CutPrefix(name, reliefFolder); lit {
				look := own[base]
				if look == nil || look.width != s.width || look.height != s.height || look.pivot != s.pivot {
					t.Errorf("%s: %s does not fit its picture", theme.name, name)
				}
				continue
			}
			old := classic[name]
			if old == nil {
				t.Errorf("%s: %s replaces nothing", theme.name, name)
				continue
			}
			if !framesFit(name, len(s.frames), len(old.frames)) {
				t.Errorf("%s: %s has %d frames, want %d", theme.name, name, len(s.frames), len(old.frames))
			}
		}
		for name, s := range classic {
			if strings.HasPrefix(name, "skin/") && len(s.frames) == 1 && own[name] == nil {
				t.Errorf("%s has no %s", theme.name, name)
			}
		}
		for name := range themeExtras {
			if own[name] == nil {
				t.Errorf("%s has no %s", theme.name, name)
			}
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
	a.data = withoutPicture{testData, "themes/military/brick_wall.tga"}
	a.classic = must(loadSprites(testData))
	a.sprites, a.theme = a.classic, classicTheme
	a.useTheme("military")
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
	files := a.assets.data
	a.assets.data = withoutPicture{testData, "themes/military"}
	choose("military")
	if a.set.Theme != classicTheme || a.assets.theme != classicTheme {
		t.Errorf("after an error the settings have %q, the game has %q", a.set.Theme, a.assets.theme)
	}
	a.assets.data = files
	choose("military")
	if a.set.Theme != "military" || a.assets.theme != "military" || a.assets.sprites["crate01"] == a.assets.classic["crate01"] {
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
		`{}`: usualTheme, `{"theme":"../../maps"}`: usualTheme, `{"theme":"classic"}`: classicTheme, `{"theme":"arcade"}`: usualTheme,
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

func TestWearIsPaintedBeforeTheFrame(t *testing.T) {
	a := silent()
	a.sprites = must(loadTheme(testData, must(loadSprites(testData)), usualTheme))
	clean := a.sprites["skin/red"]
	var w wear
	w.follow(hurtTank(0.5), nil)
	if w.look(a, "skin/red") != clean || w.picture != nil {
		t.Error("a look at the tank paints its damage")
	}
	w.paint(a, "skin/red")
	first := w.look(a, "skin/red")
	if first == clean || first != w.picture {
		t.Error("the painted damage is not seen")
	}
	if w.look(a, "skin/blue") != a.sprites["skin/blue"] {
		t.Error("the damage is of another tank")
	}
	a.themeLoads++
	if w.look(a, "skin/red") != clean {
		t.Error("the damage is of another theme")
	}
	w.follow(hurtTank(0), nil)
	w.paint(a, "skin/red")
	if w.picture != nil || w.look(a, "skin/red") != clean {
		t.Error("a repaired tank is still worn")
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

func TestRepairPulses(t *testing.T) {
	classic := must(loadSprites(testData))
	s := classic.get("pu_health")
	least, most := float32(1), float32(1)
	for i := range 120 {
		k := s.scaleAt(float64(i) / 60)
		least, most = min(least, k), max(most, k)
	}
	if least < 0.8 || least > 0.95 || most < 1.05 || most > 1.2 {
		t.Errorf("size from %v to %v", least, most)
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

func TestCratesShowDamage(t *testing.T) {
	for health, want := range map[float32]int{100: -1, 99: 0, 67: 0, 60: 1, 34: 1, 20: 2, 0: 2, 120: -1} {
		if got := crateDamage(sim.BodyState{Health: health, HealthMax: 100}); got != want {
			t.Errorf("health %v: %d, want %d", health, got, want)
		}
	}
	if got := crateDamage(sim.BodyState{}); got != -1 {
		t.Errorf("no health: %d", got)
	}
}

func TestBrokenCrateGivesSplinters(t *testing.T) {
	g, _ := predictedGame(t)
	g.assets.sprites = must(loadTheme(testData, must(loadSprites(testData)), "military"))
	count := func(sprite string) (n int) {
		for _, p := range g.effects.particles {
			if p.sprite == sprite {
				n++
			}
		}
		return n
	}
	shoot := func(healthMax float32) int {
		g.effects.particles = nil
		g.bodies[900] = sim.BodyState{ID: 900, Kind: sim.KindCrate, Health: healthMax, HealthMax: healthMax}
		g.hit(sim.Event{Type: sim.EventHit, Kind: sim.KindTankBullet, Body: 900, Dir: sim.Vec2{X: 1}})
		return count("particle_wood")
	}
	if weak, strong := shoot(50), shoot(0); weak != 1 || strong != 0 {
		t.Errorf("a hit gives %d splinters, %d of a crate that cannot be broken", weak, strong)
	}
	g.effects.particles = nil
	g.bodyGone(sim.Removed{ID: 900, Kind: sim.KindCrate, Destroyed: true})
	if wood, bricks := count("particle_wood"), count("particle_brick"); wood != 7 || bricks != 0 {
		t.Errorf("%d splinters, %d bricks", wood, bricks)
	}
	for range 30 {
		g.effects.step(1. / 60)
	}
	i := slices.IndexFunc(g.effects.marks, func(t trace) bool { return t.sprite == "particle_wood" })
	if i < 0 {
		t.Fatal("splinters do not stay on the floor")
	}
	before := g.effects.marks[i].pos
	g.effects.step(1. / 60)
	if _, landed := g.effects.marks[i].flight(); !landed || g.effects.marks[i].pos != before || count("particle_wood") != 0 {
		t.Error("a splinter still moves")
	}
}

func TestDetailIsDrawnOnlyWhenItIsSeen(t *testing.T) {
	a := &app{set: defaultSettings()}
	for height, want := range map[int]bool{0: false, 768: false, 1080: true, 1440: true} {
		a.finalHeight = height
		if got := a.wantsDetail(); got != want {
			t.Errorf("a screen of %d lines: %v", height, got)
		}
	}
	a.set.Detail = false
	if a.wantsDetail() {
		t.Error("the setting does not work")
	}
}

func TestPicturesAreSharpAtTheirOwnSize(t *testing.T) {
	plain, soft := &sprite{}, &sprite{smooth: true}
	for _, x := range []struct {
		s        *sprite
		enlarged float64
		turned   bool
		want     ebiten.Filter
	}{
		{plain, 1, false, ebiten.FilterNearest}, {plain, 2, false, ebiten.FilterNearest}, {plain, 1.3, false, ebiten.FilterPixelated},
		{plain, 2, true, ebiten.FilterPixelated}, {plain, 1, true, ebiten.FilterLinear}, {plain, 0.5, false, ebiten.FilterLinear},
		{soft, 2, false, ebiten.FilterLinear},
	} {
		if got := filterFor(x.s, x.enlarged, x.turned); got != x.want {
			t.Errorf("enlarged %v, turned %v: filter %v, want %v", x.enlarged, x.turned, got, x.want)
		}
	}
}

func TestDenseThemeKeepsTheSizes(t *testing.T) {
	classic := must(loadSprites(testData))
	own := must(loadPictures(testData, "themes/"+usualTheme))
	if s := classic["particle_wood"]; s.width != 16 {
		t.Errorf("a splinter of Classic has width %v", s.width)
	}
	for _, name := range []string{"skin/blue", "weap_cannon", "projectile_rocket", "brick_wall", "concrete_wall", "wood", "water", "background"} {
		s, old := own[name], classic[name]
		if s.frames[0].Bounds().Dx() != 2*int(s.width) {
			t.Errorf("%s is not dense", name)
		}
		if name != "background" && (s.width != old.width || s.height != old.height || s.pivot != old.pivot) {
			t.Errorf("%s: %v x %v around %v, want %v x %v around %v", name, s.width, s.height, s.pivot, old.width, old.height, old.pivot)
		}
	}
}

func TestHologramsStandOnTheirBase(t *testing.T) {
	own := must(loadPictures(testData, "themes/"+usualTheme))
	for _, name := range []string{"pu_health", "pu_inv", "pu_shock", "pu_booster"} {
		s := own[name]
		if s.pivot.X != s.width/2 || s.pivot.Y <= s.height/2 {
			t.Errorf("%s of %v x %v stands on %v", name, s.width, s.height, s.pivot)
		}
		if turn := float32(len(s.frames)) / s.rate; turn < 1.5 || turn > 4 {
			t.Errorf("%s repeats in %v seconds", name, turn)
		}
	}
}
