package script

import (
	"bytes"
	"log/slog"
	"os"
	"slices"
	"strings"
	"testing"

	"tzod/internal/mapfile"
	"tzod/internal/sim"
)

func start(t *testing.T, mapName, mod string) (*Engine, *bytes.Buffer) {
	t.Helper()
	data, err := os.ReadFile("../../data/maps/" + mapName + ".tzod")
	if err != nil {
		t.Fatal(err)
	}
	m, err := mapfile.Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	w, err := sim.NewWorld(m, 1)
	if err != nil {
		t.Fatal(err)
	}
	log := &bytes.Buffer{}
	e, err := StartMap(w, m, mod, slog.New(slog.NewTextHandler(log, nil)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(e.Close)
	return e, log
}

func run(e *Engine, seconds float64) {
	for range int(seconds * sim.TickRate) {
		if !e.Frozen() {
			e.World().Step()
		}
		e.Step()
	}
}

// expect runs a script that reports its result with message().
func expect(t *testing.T, code, want string) {
	t.Helper()
	e, log := start(t, "dm1", code)
	run(e, 0.2)
	if got := strings.Join(e.TakeMessages(), ";"); got != want {
		t.Errorf("%s\n got %q\nwant %q\nlog: %s", code, got, want, log)
	}
}

func TestBothGenerationsOfAPI(t *testing.T) {
	expect(t, `actor("wall_brick", 100, 100, {name="w"}); message(tostring(exists("w")) .. " " .. objtype("w"))`, "true wall_brick")
	expect(t, `world.actor("wall_brick", 100, 100, {name="w"}); message(tostring(world.exists "w") .. " " .. object.type(world.object "w"))`, "true wall_brick")
	expect(t, `actor("wall_brick", 100, 100, {name="w"}); damage(1000, "w"); message(tostring(exists "w"))`, "false")
	expect(t, `local w = world.actor("wall_brick", 100, 100); object.damage(w, 20); message(w.health)`, "30")
	expect(t, `local o = actor("turret_cannon", 200, 200, {name="t", team=2, dir=1.5}); setposition("t", 300, 250)
		local x, y = position(object("t")); message(x .. " " .. y .. " " .. pget("t", "team"))`, "300 250 2")
	expect(t, `local o = actor("weap_gauss", 200, 200); o.respawn_time = 2500; message(o.respawn_time)`, "2500")
	expect(t, `pushcmd(function() message "b" end, 0.1); pushcmd(function() message "a" end)`, "a;b")
	expect(t, `local ok, err = pcall(function() object "nobody" end); message(err:match("does not exist"))`, "does not exist")
	expect(t, `local ok, err = pcall(function() actor("wall_brick", 1, 1).corner = 9 end); message(err:match("out of range"))`, "out of range")
	expect(t, `message(tostring(dofile) .. tostring(io) .. tostring(os) .. tostring(require))`, "nilnilnilnil")
}

func TestEndlessScriptIsStopped(t *testing.T) {
	e, log := start(t, "dm1", `pushcmd(function() while true do end end)`)
	run(e, 0.1)
	if !strings.Contains(log.String(), "script failed") {
		t.Errorf("no error in the log: %s", log)
	}
	run(e, 0.1) // the engine still works
}

// TestTriggerMap checks the only deathmatch map that has a script: a tank in
// the area of a trigger makes it build two walls.
func TestTriggerMap(t *testing.T) {
	e, log := start(t, "DM-BLOODY DAY", "")
	w := e.World()
	p := w.AddPlayer("a", "", "", 0)
	run(e, 2.5)
	tank := p.Tank()
	if tank == nil {
		t.Fatal("no tank")
	}
	before := w.BodyCount()
	for _, x := range []float32{640, 660, 680, 700, 720, 740, 760, 780, 800} {
		for y := float32(560); y < 860 && w.Find("w1") == nil; y += 20 {
			if err := w.Move(tank, sim.Vec2{X: x, Y: y}); err != nil {
				t.Fatal(err)
			}
			run(e, 0.05)
			if tank = p.Tank(); tank == nil {
				run(e, 2.5)
				tank = p.Tank()
			}
		}
	}
	if w.Find("w1") == nil || w.Find("w2") == nil {
		t.Errorf("the walls were not built, bodies %d -> %d, log: %s", before, w.BodyCount(), log)
	}
}

func scenario(t *testing.T, name string) (*Engine, *bytes.Buffer) {
	t.Helper()
	code, err := os.ReadFile("../../data/campaign/" + name + ".lua")
	if err != nil {
		t.Fatal(err)
	}
	log := &bytes.Buffer{}
	e, err := StartScenario(string(code), os.DirFS("../../data"), 1, slog.New(slog.NewTextHandler(log, nil)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(e.Close)
	return e, log
}

// TestBattleCity wins and loses the old campaign. Its script is original, only
// the messages are translated.
func TestBattleCity(t *testing.T) {
	e, log := scenario(t, "Battle City")
	stage := func() string { name, _ := e.Map(); return name[strings.LastIndex(name, "/")+1:] }
	if got := stage(); got != "1.map" {
		t.Fatalf("started with %s", got)
	}
	if n := len(e.World().Players()); n != 4 {
		t.Fatalf("%d players, want one human and three enemies", n)
	}
	// Kill enemies until the next stage.
	for i := 0; stage() == "1.map" && i < 200; i++ {
		run(e, 0.5)
		for _, p := range slices.Clone(e.World().Players()) {
			if tank := p.Tank(); p.IsBot() && tank != nil {
				e.World().Damage(tank, 10000)
			}
		}
	}
	if got := stage(); got != "2.map" {
		t.Fatalf("after the victory the map is %s, log: %s", got, log)
	}
	messages := e.TakeMessages()
	if len(messages) == 0 || messages[len(messages)-1] != "Victory!" {
		t.Errorf("messages: %q", messages)
	}
	// Destroy the base.
	base := false
	e.World().Bodies(func(b *sim.Body) {
		if b.Kind == sim.KindUserObject && b.OnDestroy != "" {
			base = true
			defer e.World().Damage(b, 100000)
		}
	})
	if !base {
		t.Fatal("no base on the second map")
	}
	run(e, 10)
	if got := stage(); got != "defeat.map" {
		t.Errorf("after the defeat the map is %s", got)
	}
	if strings.Contains(log.String(), "failed") {
		t.Errorf("errors in the log: %s", log)
	}
}

func TestDemoScenario(t *testing.T) {
	e, log := scenario(t, "Demo")
	run(e, 60)
	if n := len(e.TakeMessages()); n < 8 {
		t.Errorf("only %d messages", n)
	}
	if strings.Contains(log.String(), "failed") {
		t.Errorf("errors in the log: %s", log)
	}
}

// TestDecodeOldTexts checks that mods in Windows-1251 stay readable.
func TestDecodeOldTexts(t *testing.T) {
	for in, want := range map[string]string{
		"\xcf\xee\xe1\xe5\xe4\xe0!": "\u041f\u043e\u0431\u0435\u0434\u0430!",
		"\xb8 \x97 \xa8":            "\u0451 - \u0401",
		"plain":                     "plain",
	} {
		if got := decode(in); got != want {
			t.Errorf("decode(%q) = %q, want %q", in, got, want)
		}
	}
}
