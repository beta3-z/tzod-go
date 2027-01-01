package client

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/hajimehoshi/ebiten/v2"

	"tzod/internal/protocol"
	"tzod/internal/server"
	"tzod/internal/sim"
)

type visitor struct {
	t      *testing.T
	a      *app
	screen *ebiten.Image
	x, y   float32
}

func newVisitor(t *testing.T) *visitor {
	h, a := newHand(t)
	a.editor = nil
	a.set.Roster = server.UsualBots(3, sim.Medium)
	a.set.Lang = "en"
	a.open((*shell).mainPage)
	v := &visitor{t: t, a: a, screen: h.screen}
	v.tick(input{})
	return v
}

func (v *visitor) tick(in input, pressed ...ebiten.Key) {
	in.x, in.y = v.x, v.y
	in.held = func(ebiten.Key) bool { return false }
	in.pressed = func(k ebiten.Key) bool { return slices.Contains(pressed, k) }
	in.keys = pressed
	if v.a.menu != nil {
		v.a.shell.update(in, 1024, viewHeight)
		v.a.shell.show(&canvas{dst: v.screen, sprites: v.a.assets.sprites})
	}
}

func (v *visitor) press(keys ...ebiten.Key) { v.tick(input{}, keys...) }

func (v *visitor) click(x, y float32) {
	v.x, v.y = x, y
	v.tick(input{left: mouseButton{down: true, pressed: true}})
	v.tick(input{left: mouseButton{released: true}})
}

func TestPagesByKeyboard(t *testing.T) {
	v := newVisitor(t)
	names := map[int]string{0: "campaign", 1: "setup", 2: "join", 3: "host", 5: "settings"}
	for i, name := range names {
		v.a.open((*shell).mainPage)
		v.press()
		v.press(ebiten.KeyArrowDown)
		for range i {
			v.press(ebiten.KeyArrowDown)
		}
		if got := v.a.shell.spot; got != i {
			t.Errorf("%s: the button %d is chosen, want %d", name, got, i)
		}
		v.press(ebiten.KeyEnter)
		v.press()
		before := v.a.shell.spots
		if len(before) < 2 {
			t.Errorf("%s: %d buttons", name, len(before))
		}
		for range 40 {
			v.press(ebiten.KeyTab)
			v.press(ebiten.KeyArrowDown)
			v.press(ebiten.KeyArrowRight)
		}
		v.a.shell.focus = ""
		v.press(ebiten.KeyEscape)
		v.press()
		if n := len(v.a.shell.spots); n != 8 {
			t.Errorf("%s: not back in the main menu, %d buttons", name, n)
		}
	}
}

func TestSetupPage(t *testing.T) {
	v := newVisitor(t)
	a := v.a
	a.open((*shell).setupPage)
	v.press()
	if a.shell.scroll == 0 {
		t.Error("the chosen map is not shown")
	}

	for range 20 {
		v.press(ebiten.KeyPageUp)
	}
	v.click(100, 160)
	if a.set.Map != a.assets.maps[0] {
		t.Errorf("chosen %q, want %q", a.set.Map, a.assets.maps[0])
	}
	v.click(150, 72)
	v.tick(input{typed: []rune("dm3")})
	v.press(ebiten.KeyEnter)
	v.click(100, 160)
	if !strings.Contains(strings.ToLower(a.set.Map), "dm3") {
		t.Errorf("chosen %q after the search", a.set.Map)
	}
	for range 20 {
		s := &a.shell
		last := s.spots[len(s.spots)-2]
		v.click(last.x+last.w/2, last.y+last.h/2)
	}
	if len(a.set.Roster) != maxBots {
		t.Errorf("%d bots", len(a.set.Roster))
	}
	seen := map[string]bool{}
	for _, b := range a.set.Roster {
		seen[b.Nick] = true
	}
	if len(seen) < 12 {
		t.Errorf("only %d names of bots", len(seen))
	}
}

func TestNewActionDoesNotTakeAChosenKey(t *testing.T) {
	old := bindings{actLights: {"R", ""}}
	if old.keys(actLights)[0] != ebiten.KeyR || old.keys(actReload)[0] != -1 {
		t.Errorf("R: headlights %v, reload %v", old.keys(actLights), old.keys(actReload))
	}
	if (bindings{}).keys(actReload)[0] != ebiten.KeyR {
		t.Error("R does not reload")
	}
}

func TestFreedKeyReturnsToItsAction(t *testing.T) {
	old := bindings{actLights: {"R", ""}}
	for name, b := range map[string]bindings{
		"moved":       old.with(actLights, 0, ebiten.KeyF),
		"cleared":     old.with(actLights, 0, -1),
		"moved later": old.with(actFire, 1, ebiten.KeyQ).with(actLights, 0, ebiten.KeyL),
	} {
		if b.keys(actReload)[0] != ebiten.KeyR {
			t.Errorf("%s: reload has %v in %v", name, b.keys(actReload), b)
		}
	}
	if b := (bindings{}).with(actReload, 0, -1).with(actLights, 0, ebiten.KeyL); b.keys(actReload)[0] != -1 {
		t.Errorf("a cleared action got its key back: %v", b)
	}
}

func TestKeysAreBound(t *testing.T) {
	var b bindings
	if b.keys(actForward) != [2]ebiten.Key{ebiten.KeyW, ebiten.KeyArrowUp} {
		t.Error("wrong usual keys")
	}
	b = b.with(actFire, 0, ebiten.KeyW)
	if b.keys(actFire)[0] != ebiten.KeyW || b.keys(actForward) != [2]ebiten.Key{-1, ebiten.KeyArrowUp} {
		t.Errorf("a key does two things: %v", b)
	}
	b = b.with(actForward, 0, ebiten.KeyW).with(actFire, 0, ebiten.KeySpace)
	if len(b) != 0 {
		t.Errorf("usual keys are kept: %v", b)
	}
	b = b.with(actChat, 1, -1)
	if b.keys(actChat) != [2]ebiten.Key{ebiten.KeyT, -1} {
		t.Errorf("not cleared: %v", b)
	}
	for _, a := range actions {
		for _, k := range a.keys {
			if k >= 0 && keyByName(keyName(k)) != k {
				t.Errorf("%v is not read back", k)
			}
		}
	}

	v := newVisitor(t)
	s := &v.a.shell
	s.openSettings((*shell).mainPage)
	s.tab = 1
	v.press()
	s.binding, s.place = actPickup, 0
	v.press(ebiten.KeyF11)
	if s.binding == "" {
		t.Error("a reserved key is taken")
	}
	v.press(ebiten.KeyQ)
	if s.binding != "" || v.a.set.Keys.keys(actPickup)[0] != ebiten.KeyQ {
		t.Errorf("not bound: %v", v.a.set.Keys)
	}
	v.a.set.Names = true
	v.a.saveSettings()
	if again := must(loadSettings()); again.Keys.keys(actPickup)[0] != ebiten.KeyQ || len(again.Roster) != 3 || !again.Names {
		t.Errorf("not saved: %+v", again)
	}
}

func TestOldSettings(t *testing.T) {
	newHand(t)
	if err := writeStored(settingsNow, []byte(`{"nick":"Игрок","bots":5,"difficulty":2,"night":true}`)); err != nil {
		t.Fatal(err)
	}
	s := must(loadSettings())
	if s.Nick != "Игрок" || len(s.Roster) != 5 || s.Roster[4].Difficulty != sim.Hard || !s.Night || s.Names || s.Lang != "en" || s.Look != usualLook {
		t.Errorf("got %+v", s)
	}
	for text, want := range map[string]int{`{"look":0}`: 0, `{"look":900}`: 100, `{"look":-5}`: 0} {
		if s := must(parseSettings([]byte(text))); s.Look != want {
			t.Errorf("%s: look %d", text, s.Look)
		}
	}
	if err := writeStored(settingsNow, []byte(`{"roster":[]}`)); err != nil {
		t.Fatal(err)
	}
	if s := must(loadSettings()); s.Roster == nil || len(s.Roster) != 0 {
		t.Errorf("nobody becomes %d bots", len(s.Roster))
	}
}

func TestCampaignRules(t *testing.T) {
	tiers := must(loadCampaign(testData))
	if len(tiers) != 3 || len(tiers[0].missions) != 4 {
		t.Fatalf("got %+v", tiers)
	}
	m := tiers[0].missions[1]
	if m.mapName != "dm2" || m.frags != 10 || m.minutes != 3 || len(m.bots) != 2 || m.bots[1].Nick != "Sulik" || m.bots[1].Skin != "yellow" {
		t.Errorf("got %+v", m)
	}
	s := settings{Stars: map[string]int{}}
	for i := range 4 {
		if s.tierOpen(tiers, 1) {
			t.Errorf("open after %d maps", i)
		}
		s.Stars[tiers[0].key(i)] = 1 + i%3
	}
	if !s.tierOpen(tiers, 1) || s.tierOpen(tiers, 2) {
		t.Error("the second tier must be open, and the third one must not")
	}
	players := func(mine, bot int32) []protocol.Player {
		return []protocol.Player{{ID: 1, Score: mine}, {ID: 2, Bot: true, Score: bot}, {ID: 3, Bot: true, Score: -5}}
	}
	if !victory(players(3, 2), 1) || victory(players(2, 2), 1) || victory(players(-6, -7), 1) || victory(nil, 1) {
		t.Error("wrong winner")
	}
}

func TestMission(t *testing.T) {
	v := newVisitor(t)
	a := v.a
	a.tiers = []tier{{"T", []mission{{"dm1", 5, 0.05, nil}, {"dm2", 5, 0.05, nil}}}}
	a.set.Difficulty = 1
	a.home = (*shell).campaignPage
	a.startMission(campaignGame{0, 0})
	defer func() { a.leave("") }()
	for start := time.Now(); a.game == nil || a.menu == nil; time.Sleep(4 * time.Millisecond) {
		a.receive()
		if a.link == nil || time.Since(start) > 15*time.Second {
			t.Fatalf("not finished, notice %q", a.notice)
		}
	}
	v.press()
	if !a.won || a.set.Stars["T/dm1"] != 2 || a.mission == nil {
		t.Errorf("won %v, stars %v", a.won, a.set.Stars)
	}
	if next, ok := a.nextMission(); !ok || next.mission != 1 {
		t.Errorf("next %v %v", next, ok)
	}
	v.press(ebiten.KeyEscape)
	if a.link != nil || a.menu == nil || a.mission != nil {
		t.Error("not back in the campaign")
	}
}

func TestTurnGun(t *testing.T) {
	if turn, _ := turnGun(false, false, false, 1); turn {
		t.Error("the gun turns by itself")
	}
	if turn, angle := turnGun(true, false, true, 1); !turn || angle != 0 {
		t.Error("both keys must center the gun")
	}
	if _, angle := turnGun(false, false, true, 1); angle <= 1 {
		t.Error("wrong side")
	}
}

func TestRemember(t *testing.T) {
	var list []string
	for _, s := range []string{"a", "b", "c", "a", "d", "e", "f", "g"} {
		list = remember(list, s)
	}
	if !slices.Equal(list, []string{"g", "f", "e", "d", "a", "c"}) {
		t.Errorf("got %v", list)
	}
}

func keysOf(list ...ebiten.Key) func(ebiten.Key) bool {
	return func(k ebiten.Key) bool { return slices.Contains(list, k) }
}

func TestFullScreenKeys(t *testing.T) {
	const f, ctrl, meta = ebiten.KeyF, ebiten.KeyControl, ebiten.KeyMeta
	for _, c := range []struct {
		name          string
		system        string
		held, pressed []ebiten.Key
		toggle, taken bool
	}{
		{"F11 on a Mac", "darwin", nil, []ebiten.Key{ebiten.KeyF11}, true, false},
		{"F11 on Linux", "linux", nil, []ebiten.Key{ebiten.KeyF11}, true, false},
		{"Ctrl+Cmd+F on a Mac", "darwin", []ebiten.Key{f, ctrl, meta}, []ebiten.Key{f}, true, true},
		{"Ctrl+Meta+F on Windows", "windows", []ebiten.Key{f, ctrl, meta}, []ebiten.Key{f}, false, false},
		{"Ctrl+Meta+F in a browser", "js", []ebiten.Key{f, ctrl, meta}, []ebiten.Key{f}, false, false},
		{"F", "darwin", []ebiten.Key{f}, []ebiten.Key{f}, false, false},
		{"Cmd+F", "darwin", []ebiten.Key{f, meta}, []ebiten.Key{f}, false, false},
		{"Ctrl+F", "darwin", []ebiten.Key{f, ctrl}, []ebiten.Key{f}, false, false},
		{"Cmd after F", "darwin", []ebiten.Key{f, ctrl, meta}, []ebiten.Key{meta}, false, false},
	} {
		var s screenKey
		if toggle := s.step(c.system, keysOf(c.held...), keysOf(c.pressed...)); toggle != c.toggle || s.taken != c.taken {
			t.Errorf("%s: toggle %v, taken %v", c.name, toggle, s.taken)
		}
	}

	var s screenKey
	s.step("darwin", keysOf(f, ctrl, meta), keysOf(f))
	if s.step("darwin", keysOf(f), keysOf()) || !s.taken {
		t.Error("F works before it is released")
	}
	if s.step("darwin", keysOf(), keysOf()) || s.taken {
		t.Error("F is taken after it is released")
	}
}

func TestTakenKeyDoesNothing(t *testing.T) {
	usual := bindings{}.with(actFire, 1, ebiten.KeyQ)
	b := usual.without(ebiten.KeyF)
	for _, a := range actions {
		want := usual.keys(a.id)
		if a.id == actLights {
			want = [2]ebiten.Key{-1, -1}
		}
		if got := b.keys(a.id); got != want {
			t.Errorf("%s: keys %v, want %v", a.id, got, want)
		}
	}

	list := []ebiten.Key{ebiten.KeyF, ebiten.KeyG}
	in := input{held: keysOf(list...), pressed: keysOf(list...), keys: list, typed: []rune("f")}.without(ebiten.KeyF)
	if in.held(ebiten.KeyF) || in.pressed(ebiten.KeyF) || slices.Contains(in.keys, ebiten.KeyF) || len(in.typed) > 0 {
		t.Error("the key is seen")
	}
	if !in.held(ebiten.KeyG) || !in.pressed(ebiten.KeyG) || !slices.Contains(in.keys, ebiten.KeyG) {
		t.Error("another key is lost")
	}
}

func TestFullScreenFollowsWindow(t *testing.T) {
	type tick struct{ now, toggle, chosen, wanted bool }
	for name, ticks := range map[string][]tick{
		"a late start":             {{false, false, false, true}, {true, false, false, true}},
		"left by the system":       {{true, false, false, true}, {false, false, true, false}, {false, true, true, true}},
		"left by a key":            {{true, true, true, false}, {true, false, false, false}, {false, false, false, false}},
		"the menu and the key":     {{true, false, false, true}, {false, true, true, false}, {false, false, false, false}},
		"entered again by the key": {{true, true, true, false}, {false, true, true, true}, {true, false, false, true}},
	} {
		f := fullScreen{wanted: true}
		for i, c := range ticks {
			if chosen := f.step(c.now, c.toggle); chosen != c.chosen || f.wanted != c.wanted {
				t.Errorf("%s, tick %d: chosen %v, wanted %v", name, i, chosen, f.wanted)
			}
		}
	}
}

func TestFullScreenFlagIsNotSaved(t *testing.T) {
	v := newVisitor(t)
	a := v.a
	t.Cleanup(func() { ebiten.SetFullscreen(false) })
	is := func(when string, now, saved bool) {
		t.Helper()
		if ebiten.IsFullscreen() != now {
			t.Errorf("%s: full screen is %v", when, !now)
		}
		if must(loadSettings()).FullScreen != saved {
			t.Errorf("%s: %v is saved", when, !saved)
		}
	}
	a.opt.FullScreen = true
	a.startFullScreen()
	a.stepFullScreen(false)
	a.set.Volume = 10
	a.applySettings()
	a.saveSettings()
	is("the flag", true, false)

	a.stepFullScreen(true)
	is("left by a key", false, false)
	a.stepFullScreen(true)
	a.stepFullScreen(false)
	is("entered by a key", true, true)

	ebiten.SetFullscreen(false)
	a.stepFullScreen(false)
	a.applySettings()
	is("left by the system", false, false)

	a.shell.openSettings((*shell).mainPage)
	a.shell.tab = 2
	v.press()
	button := a.shell.spots[len(a.shell.spots)-4-lightLevels-len(themes)]
	v.click(button.x+button.w/2, button.y+button.h/2)
	is("entered in the settings", true, true)
}

func TestReliefIsTurnedOffInSettings(t *testing.T) {
	v := newVisitor(t)
	a := v.a
	a.applySettings()
	if a.assets.flat {
		t.Fatal("relief is off by default")
	}
	a.shell.openSettings((*shell).mainPage)
	a.shell.tab = 2
	v.press()
	button := a.shell.spots[len(a.shell.spots)-1-len(themes)]
	v.click(button.x+button.w/2, button.y+button.h/2)
	if a.set.Relief || !a.assets.flat || a.set.Light != softLight {
		t.Errorf("relief %v, flat %v, light %d", a.set.Relief, a.assets.flat, a.set.Light)
	}
}
