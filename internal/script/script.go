// Package script runs Lua scripts of maps, mods and scenarios. It supports the
// names of functions both from the last version of the original game (modules
// "world" and "object") and from the older ones, which most mods were made for.
package script

import (
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"math"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	lua "github.com/yuin/gopher-lua"

	"tzod/internal/mapfile"
	"tzod/internal/sim"
)

const (
	maxDelayed  = 10000 // functions in the queue of pushcmd
	maxMessages = 20    // to show at once
)

// Engine runs scripts for one match.
type Engine struct {
	L        *lua.LState
	log      *slog.Logger
	files    fs.FS // nil if scripts may not change maps
	world    *sim.World
	night    bool
	mapName  string
	mapData  []byte
	frozen   bool
	queue    []delayed
	messages []string
	seed     uint32

	watch    *watch      // of the current call
	charged  int         // bytes since the last check
	nextWalk time.Time   // not earlier
	own      int         // bytes that are surely its own since the last walk
	unseen   int         // bytes taken by a Go function that is running
	grown    uint64      // bytes allocated since the last measurement
	given    int         // bytes of texts given to objects
	timeouts []time.Time // recent
	stopped  bool        // the scripts have broken the limits
}

type delayed struct {
	run  *lua.LFunction
	left float64 // seconds
}

func newEngine(log *slog.Logger, files fs.FS) *Engine {
	e := &Engine{log: log, files: files}
	e.L = lua.NewState(lua.Options{SkipOpenLibs: true, RegistryMaxSize: maxStack})
	for name, open := range map[string]lua.LGFunction{
		lua.BaseLibName: lua.OpenBase, lua.TabLibName: lua.OpenTable, lua.StringLibName: lua.OpenString, lua.MathLibName: lua.OpenMath,
	} {
		e.L.Push(e.L.NewFunction(open))
		e.L.Push(lua.LString(name))
		e.L.Call(1, 0)
	}
	// Scripts may come with maps, so they must not reach files.
	for _, name := range []string{"dofile", "loadfile", "require", "module"} {
		e.L.SetGlobal(name, lua.LNil)
	}
	e.limitLibraries()
	e.register()
	return e
}

// StartMap runs the scripts of one round: the scripts of the map and maybe a
// mod, which is executed first.
func StartMap(w *sim.World, m *mapfile.Map, mod string, log *slog.Logger) (*Engine, error) {
	e := newEngine(log, nil)
	e.setWorld(w)
	if err := e.execute("mod", mod); err != nil {
		return e, err
	}
	return e, e.execute("on_init", m.Attrs["on_init"].Text)
}

// StartScenario runs a scenario that chooses maps by itself.
func StartScenario(code string, files fs.FS, seed uint32, log *slog.Logger) (*Engine, error) {
	e := newEngine(log, files)
	e.seed = seed
	if err := e.execute("scenario", code); err != nil {
		e.Close()
		return nil, err
	}
	if e.world == nil {
		e.Close()
		return nil, errors.New("the scenario has not loaded a map")
	}
	return e, nil
}

// Close frees the memory.
func (e *Engine) Close() { e.L.Close() }

// World returns the current world. A scenario may replace it at any moment.
func (e *Engine) World() *sim.World { return e.world }

// Map returns the current map of a scenario.
func (e *Engine) Map() (name string, data []byte) { return e.mapName, e.mapData }

// Night reports whether the scenario has asked for the night.
func (e *Engine) Night() bool { return e.night }

// Frozen reports whether the world must stand still.
func (e *Engine) Frozen() bool { return e.frozen }

// Stopped reports whether the scripts have broken the limits and do not run any
// more.
func (e *Engine) Stopped() bool { return e.stopped }

// TakeMessages returns texts to show to all players.
func (e *Engine) TakeMessages() []string {
	m := e.messages
	e.messages = nil
	return m
}

func (e *Engine) message(text string) {
	if len(e.messages) < maxMessages {
		e.messages = append(e.messages, text)
	}
}

func (e *Engine) setWorld(w *sim.World) {
	e.world, e.given = w, 0
	w.SetListener(&listener{e: e, w: w})
}

// Step runs delayed functions. It is called after every tick of the world. If
// they take too long, the rest of them wait for the next tick.
func (e *Engine) Step() {
	const dt = sim.Step
	for i := range e.queue {
		e.queue[i].left -= dt
	}
	for start := time.Now(); time.Since(start) < stepBudget; {
		i := slices.IndexFunc(e.queue, func(d delayed) bool { return d.left <= 0 })
		if i < 0 {
			return
		}
		f := e.queue[i].run
		e.queue = slices.Delete(e.queue, i, i+1)
		e.report("pushcmd", e.call(f, 0, nil))
	}
}

// delay queues a function. It never runs before the next tick.
func (e *Engine) delay(f *lua.LFunction, seconds float64) {
	e.queue = append(e.queue, delayed{f, max(seconds, math.SmallestNonzeroFloat64)})
}

// call runs a function with limits of time and memory.
func (e *Engine) call(f *lua.LFunction, results int, result func(), args ...lua.LValue) error {
	if e.L.Context() == nil { // otherwise a script has caused it
		defer e.watchCall()()
	}
	top := e.L.GetTop()
	defer e.L.SetTop(top)
	if err := e.L.CallByParam(lua.P{Fn: f, NRet: results, Protect: true}, args...); err != nil {
		return err
	}
	if result != nil {
		result()
	}
	return nil
}

func (e *Engine) execute(name, code string, args ...lua.LValue) error {
	if e.stopped || strings.TrimSpace(code) == "" {
		return nil
	}
	f, err := e.load(decode(code), name)
	if err != nil {
		return err
	}
	return e.call(f, 0, nil, args...)
}

func (e *Engine) report(name string, err error) {
	if err != nil {
		e.log.Warn("script failed", "script", name, "err", err)
	}
}

// decode turns texts of old scripts and maps from Windows-1251 into UTF-8.
func decode(s string) string {
	if utf8.ValidString(s) {
		return s
	}
	var b strings.Builder
	for _, c := range []byte(s) {
		switch {
		case c < 0x80:
			b.WriteByte(c)
		case c >= 0xc0:
			b.WriteRune('А' + rune(c-0xc0))
		case c == 0xa8:
			b.WriteRune('Ё')
		case c == 0xb8:
			b.WriteRune('ё')
		case c == 0x96 || c == 0x97:
			b.WriteRune('-')
		default:
			b.WriteRune(' ')
		}
	}
	return b.String()
}

// listener runs scripts of objects. Events of a world that the scenario has
// already left are ignored.
type listener struct {
	e *Engine
	w *sim.World
}

// run executes code with the given names bound to objects.
func (l *listener) run(name, code string, params string, objects ...any) {
	if code == "" || l.e.stopped || l.e.world != l.w {
		return
	}
	if params == "" {
		l.e.report(name, l.e.execute(name, code))
		return
	}
	f, err := l.e.load("return function("+params+") "+decode(code)+"\nend", name)
	if err != nil {
		l.e.report(name, err)
		return
	}
	var args []lua.LValue
	for _, o := range objects {
		args = append(args, l.e.wrap(o))
	}
	var body *lua.LFunction
	err = l.e.call(f, 1, func() { body, _ = l.e.L.Get(-1).(*lua.LFunction) })
	if err == nil && body != nil && !l.e.stopped {
		err = l.e.call(body, 0, nil, args...)
	}
	l.e.report(name, err)
}

func (l *listener) OnDamage(b *sim.Body, by *sim.Player) {
	if by != nil {
		l.run("on_damage", b.OnDamage, "who", by)
	} else {
		l.run("on_damage", b.OnDamage, "")
	}
}
func (l *listener) OnDestroy(b *sim.Body, _ *sim.Player) { l.run("on_destroy", b.OnDestroy, "") }
func (l *listener) OnPickup(p *sim.Pickup, tank *sim.Body) {
	l.run("on_pickup", p.OnPickup, "who", tank)
}
func (l *listener) OnRespawn(p *sim.Player) { l.run("on_respawn", p.OnRespawn, "") }
func (l *listener) OnDie(p *sim.Player)     { l.run("on_die", p.OnDie, "") }
func (l *listener) OnEnter(t *sim.Trigger, tank *sim.Body) {
	l.run("on_enter", t.OnEnter, "self,who", t, tank)
}
func (l *listener) OnLeave(t *sim.Trigger) { l.run("on_leave", t.OnLeave, "") }

// loadMap replaces the world.
func (e *Engine) loadMap(name string) error {
	if e.files == nil {
		return errors.New("maps can be changed only by a scenario")
	}
	data, err := fs.ReadFile(e.files, name)
	if err != nil {
		return fmt.Errorf("couldn't load map '%s'", name)
	}
	m, err := mapfile.Parse(data)
	if err != nil {
		return fmt.Errorf("couldn't load map '%s' - %w", name, err)
	}
	e.seed++
	w, err := sim.NewWorld(m, e.seed)
	if err != nil {
		return fmt.Errorf("couldn't load map '%s' - %w", name, err)
	}
	conf, _ := e.L.GetGlobal("conf").(*lua.LTable)
	if conf != nil {
		w.FragLimit = max(0, int(lua.LVAsNumber(conf.RawGetString("sv_fraglimit"))))
		w.TimeLimit = float32(max(0, lua.LVAsNumber(conf.RawGetString("sv_timelimit")))) * 60
		e.night = lua.LVAsBool(conf.RawGetString("sv_nightmode"))
	}
	e.mapName, e.mapData, e.frozen = name, data, false
	e.setWorld(w)
	return e.execute("on_init", m.Attrs["on_init"].Text)
}
