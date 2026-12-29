package script

import (
	"strings"

	lua "github.com/yuin/gopher-lua"

	"tzod/internal/sim"
)

const objectType = "object"

func (e *Engine) wrap(object any) lua.LValue {
	u := e.L.NewUserData()
	u.Value = object
	e.L.SetMetatable(u, e.L.GetTypeMetatable(objectType))
	return u
}

// find returns the object given by a reference or by a name.
func (e *Engine) find(L *lua.LState, n int) any {
	switch v := L.Get(n).(type) {
	case *lua.LUserData:
		if !sim.Alive(v.Value) {
			L.ArgError(n, "reference to dead object")
		}
		return v.Value
	case lua.LString:
		if o := e.theWorld(L).Find(string(v)); o != nil && sim.Alive(o) {
			return o
		}
		L.RaiseError("object with name '%s' does not exist", string(v))
	}
	L.TypeError(n, lua.LTUserData)
	return nil
}

func (e *Engine) theWorld(L *lua.LState) *sim.World {
	if e.world == nil {
		L.RaiseError("no map is loaded")
	}
	return e.world
}

func typed[T any](L *lua.LState, n int, o any) T {
	v, ok := o.(T)
	if !ok {
		L.ArgError(n, "incompatible object type")
	}
	return v
}

func (e *Engine) register() {
	L := e.L
	mt := L.NewTypeMetatable(objectType)
	L.SetFuncs(mt, map[string]lua.LGFunction{
		"__index": e.get, "__newindex": e.set, "__next": e.next, "__tostring": e.tostring,
	})

	world := map[string]lua.LGFunction{
		"actor": e.actor, "service": e.service, "exists": e.exists, "object": e.object,
	}
	object := map[string]lua.LGFunction{
		"damage": e.damage, "kill": e.kill, "setpos": e.setPos, "getpos": e.getPos, "type": e.typeOf, "equip": e.equip,
		"ai_march": e.missing, "ai_attack": e.missing, "ai_stop": e.missing, "ai_pickup": e.missing,
	}
	L.SetGlobal("world", L.SetFuncs(L.NewTable(), world))
	// In old scripts "object" is a function, now it is a module: let it be both.
	module := L.SetFuncs(L.NewTable(), object)
	call := L.NewTable()
	call.RawSetString("__call", L.NewFunction(func(L *lua.LState) int { L.Remove(1); return e.object(L) }))
	L.SetMetatable(module, call)
	L.SetGlobal("object", module)

	nothing := func(*lua.LState) int { return 0 }
	for name, f := range map[string]lua.LGFunction{
		"actor": e.actor, "service": e.service, "exists": e.exists,
		"damage": e.damage, "kill": e.kill, "equip": e.equip, "position": e.getPos, "setposition": e.setPos, "objtype": e.typeOf,
		"pget": e.get, "pset": e.set,
		"ai_march": e.missing, "ai_attack": e.missing, "ai_stop": e.missing, "ai_pickup": e.missing,
		"print": e.print, "message": e.showMessage, "pushcmd": e.pushCmd,
		"loadmap": e.loadMapCall, "freeze": e.freeze, "pause": e.freeze, "tcopy": e.tcopy, "reset": e.reset,
		"loadtheme": nothing, "music": nothing, "game": nothing, "quit": nothing,
	} {
		L.SetGlobal(name, L.NewFunction(f))
	}

	gc := L.NewTable()
	for _, name := range sim.Classes() {
		gc.RawSetString(name, L.NewTable())
	}
	L.SetGlobal("gc", gc)
	L.SetGlobal("user", L.NewTable())
	L.SetGlobal("conf", L.NewTable())
	L.SetGlobal("random_names", L.NewTable())
	if err := L.DoString(tankClasses); err != nil {
		panic(err) // the text is a constant
	}
}

// tankClasses is how scripts see the classes of tanks. The units are those of
// the old versions, where a tank had 400 points of health.
const tankClasses = `
classes = {
  default = {
    health = 400, percussion = 1, fragility = 1, width = 37, length = 37.5, mass = 1, inertia = 700,
    dry_fric = {450, 5000, 28}, vis_fric = {2, 2.5, 0}, power = {900, 40}, max_speed = {200, 3.4},
  },
  heavy = {
    health = 2400, percussion = 1.5, fragility = 0.8, width = 40, length = 40, mass = 2, inertia = 1000,
    dry_fric = {450, 5000, 27}, vis_fric = {2, 2.5, 9}, power = {2000, 48}, max_speed = {180, 3.5},
  },
}`

// useClass passes a class changed by a script to the world.
func (e *Engine) useClass(L *lua.LState, name string) {
	if name == "" || name == sim.DefaultTankClass || name == "heavy" {
		return
	}
	classes, _ := L.GetGlobal("classes").(*lua.LTable)
	if classes == nil {
		return
	}
	t, ok := classes.RawGetString(name).(*lua.LTable)
	if !ok {
		L.RaiseError("unknown tank class '%s'", name)
	}
	number := func(v lua.LValue) float32 { return float32(lua.LVAsNumber(v)) }
	list := func(field string) (x [3]float32) {
		if values, ok := t.RawGetString(field).(*lua.LTable); ok {
			for i := range x {
				x[i] = number(values.RawGetInt(i + 1))
			}
		}
		return x
	}
	const healthUnit = 4
	power, speed := list("power"), list("max_speed")
	c := sim.TankClass{
		Health:     number(t.RawGetString("health")) / healthUnit,
		Percussion: number(t.RawGetString("percussion")), Fragility: number(t.RawGetString("fragility")),
		Length: number(t.RawGetString("length")), Width: number(t.RawGetString("width")),
		Mass: number(t.RawGetString("mass")), Inertia: number(t.RawGetString("inertia")),
		Dry: list("dry_fric"), Viscous: list("vis_fric"), MaxSpeed: speed[0], MaxRotSpeed: speed[1],
	}
	// Now the speed defines the power of the engine, it used to be the opposite.
	if c.Viscous[0] > 0 && c.Mass > 0 {
		c.MaxSpeed = min(c.MaxSpeed, (power[0]/c.Mass-c.Dry[0])/c.Viscous[0])
	}
	if err := e.theWorld(L).SetClass(name, c); err != nil {
		L.RaiseError("%s", err)
	}
}

func (e *Engine) get(L *lua.LState) int {
	o, name := e.find(L, 1), L.CheckString(2)
	for _, p := range e.theWorld(L).Properties(o) {
		if p.Name == name {
			L.Push(toLua(p.Get()))
			return 1
		}
	}
	L.RaiseError("object of type '%s' does not have property '%s'", sim.ClassOf(o), name)
	return 0
}

func toLua(v any) lua.LValue {
	switch v := v.(type) {
	case float64:
		return lua.LNumber(v)
	case string:
		return lua.LString(v)
	}
	return lua.LNil
}

func (e *Engine) set(L *lua.LState) int {
	o := e.find(L, 1)
	e.setProperty(L, o, L.CheckString(2), L.CheckAny(3))
	return 0
}

func (e *Engine) setProperty(L *lua.LState, o any, name string, value lua.LValue) {
	var v any
	switch value := value.(type) {
	case lua.LNumber:
		v = float64(value)
	case lua.LString:
		v = string(value)
		if e.given += len(value); len(value) > maxProperty || e.given > maxGiven {
			tooLong(L)
		}
	default:
		L.RaiseError("property '%s' - unexpected %s value", name, value.Type())
	}
	if name == "class" {
		e.useClass(L, value.String())
	}
	for _, p := range e.theWorld(L).Properties(o) {
		if p.Name == name {
			if err := p.Set(v); err != nil {
				L.RaiseError("%s", err)
			}
			return
		}
	}
	L.RaiseError("object of type '%s' has no property '%s'", sim.ClassOf(o), name)
}

// setProperties applies a table given to actor or service.
func (e *Engine) setProperties(L *lua.LState, n int, o any, special ...string) {
	if L.GetTop() < n {
		return
	}
	table := L.CheckTable(n)
	// Go through the known names first, because their order matters.
	for _, p := range e.theWorld(L).Properties(o) {
		if v := table.RawGetString(p.Name); v != lua.LNil {
			e.setProperty(L, o, p.Name, v)
		}
	}
	table.ForEach(func(k, _ lua.LValue) {
		name := k.String()
		for _, s := range special {
			if s == name {
				return
			}
		}
		for _, p := range e.theWorld(L).Properties(o) {
			if p.Name == name {
				return
			}
		}
		e.log.Warn("unknown property", "object", sim.ClassOf(o), "property", name)
	})
}

func (e *Engine) next(L *lua.LState) int {
	properties := e.theWorld(L).Properties(e.find(L, 1))
	i := 0
	if key := L.Get(2); key != lua.LNil {
		for i = range properties {
			if properties[i].Name == key.String() {
				break
			}
		}
		i++
	}
	if i >= len(properties) {
		L.Push(lua.LNil)
		return 1
	}
	L.Push(lua.LString(properties[i].Name))
	L.Push(toLua(properties[i].Get()))
	return 2
}

func (e *Engine) tostring(L *lua.LState) int {
	u := L.CheckUserData(1)
	L.Push(lua.LString("object: " + sim.ClassOf(u.Value)))
	return 1
}

// actor("type name", x, y [, properties])
func (e *Engine) actor(L *lua.LState) int {
	o, err := e.theWorld(L).Create(L.CheckString(1), checkPoint(L, 2))
	if err != nil {
		L.RaiseError("%s", err)
	}
	e.setProperties(L, 4, o)
	L.Push(e.wrap(o))
	return 1
}

func checkPoint(L *lua.LState, n int) sim.Vec2 {
	return sim.Vec2{X: float32(L.CheckNumber(n)), Y: float32(L.CheckNumber(n + 1))}
}

// service("type name" [, properties])
func (e *Engine) service(L *lua.LState) int {
	w := e.theWorld(L)
	params := L.OptTable(2, L.NewTable())
	field := func(name string) string { return lua.LVAsString(params.RawGetString(name)) }
	team := int(lua.LVAsNumber(params.RawGetString("team")))
	e.useClass(L, field("class"))
	var p *sim.Player
	switch name := L.CheckString(1); name {
	case "player", "player_local":
		e.checkPlayers(L)
		p = w.AddPlayer("Player", field("class"), "", team)
		p.Local = true
	case "ai", "player_ai":
		e.checkPlayers(L)
		// There were five levels, now there are three.
		difficulty := sim.Medium
		if level, ok := params.RawGetString("level").(lua.LNumber); ok && level >= 3 {
			difficulty = sim.Hard
		}
		p = w.AddBot("Bot", field("class"), "", team, difficulty)
	case "msgbox":
		// There are no dialogs in a network game: the first option is chosen.
		e.message(decode(field("text")))
		if code := field("on_select"); code != "" {
			f, err := e.load("return function(n) "+decode(code)+"\nend", "on_select")
			if err != nil {
				L.RaiseError("%s", err)
			}
			L.Push(f)
			L.Call(0, 1)
			L.Push(lua.LNumber(1))
			L.Call(1, 0)
		}
		return 0
	default:
		L.RaiseError("unknown type '%s'", name)
	}
	e.setProperties(L, 2, p, "level")
	L.Push(e.wrap(p))
	return 1
}

func (e *Engine) checkPlayers(L *lua.LState) {
	if len(e.world.Players()) >= maxPlayers {
		L.RaiseError("too many players")
	}
}

func (e *Engine) object(L *lua.LState) int {
	L.Push(e.wrap(e.find(L, 1)))
	return 1
}

func (e *Engine) exists(L *lua.LState) int {
	o := e.theWorld(L).Find(L.CheckString(1))
	L.Push(lua.LBool(o != nil && sim.Alive(o)))
	return 1
}

// damage(victim, hp), in old scripts damage(hp, victim)
func (e *Engine) damage(L *lua.LState) int {
	victim, hp := 1, 2
	if L.Get(1).Type() == lua.LTNumber {
		victim, hp = 2, 1
	}
	b := typed[*sim.Body](L, victim, e.find(L, victim))
	e.theWorld(L).Damage(b, float32(L.CheckNumber(hp)))
	return 0
}

func (e *Engine) kill(L *lua.LState) int {
	e.theWorld(L).Kill(e.find(L, 1))
	return 0
}

func (e *Engine) setPos(L *lua.LState) int {
	if err := e.theWorld(L).Move(e.find(L, 1), checkPoint(L, 2)); err != nil {
		L.RaiseError("%s", err)
	}
	return 0
}

func (e *Engine) getPos(L *lua.LState) int {
	p, ok := sim.Position(e.find(L, 1))
	if !ok {
		L.ArgError(1, "incompatible object type")
	}
	L.Push(lua.LNumber(p.X))
	L.Push(lua.LNumber(p.Y))
	return 2
}

func (e *Engine) typeOf(L *lua.LState) int {
	L.Push(lua.LString(sim.ClassOf(e.find(L, 1))))
	return 1
}

func (e *Engine) equip(L *lua.LState) int {
	tank := typed[*sim.Body](L, 1, e.find(L, 1))
	item := typed[*sim.Pickup](L, 2, e.find(L, 2))
	if err := e.theWorld(L).Equip(tank, item); err != nil {
		L.RaiseError("%s", err)
	}
	return 0
}

func (e *Engine) missing(L *lua.LState) int {
	L.RaiseError("not implemented") // as in the last version of the original
	return 0
}

func (e *Engine) print(L *lua.LState) int {
	var words []string
	for i := range L.GetTop() {
		words = append(words, L.ToStringMeta(L.Get(i+1)).String())
	}
	e.log.Info("script", "print", strings.Join(words, " "))
	return 0
}

func (e *Engine) showMessage(L *lua.LState) int {
	e.message(L.ToStringMeta(L.CheckAny(1)).String())
	return 0
}

// pushcmd(function [, delay])
func (e *Engine) pushCmd(L *lua.LState) int {
	f := L.CheckFunction(1)
	if len(e.queue) >= maxDelayed {
		L.RaiseError("too many delayed functions")
	}
	e.delay(f, float64(L.OptNumber(2, 0)))
	return 0
}

func (e *Engine) loadMapCall(L *lua.LState) int {
	if err := e.loadMap(L.CheckString(1)); err != nil {
		L.RaiseError("%s", err)
	}
	return 0
}

func (e *Engine) freeze(L *lua.LState) int {
	e.frozen = L.CheckBool(1)
	return 0
}

// reset is called by scenarios before they begin.
func (e *Engine) reset(*lua.LState) int {
	e.queue = nil
	return 0
}

// tcopy makes a deep copy of a table.
func (e *Engine) tcopy(L *lua.LState) int {
	seen := map[*lua.LTable]*lua.LTable{}
	var copyOf func(t *lua.LTable) *lua.LTable
	copyOf = func(t *lua.LTable) *lua.LTable {
		if c := seen[t]; c != nil {
			return c
		}
		c := L.NewTable()
		seen[t] = c
		e.charge(L, 400)
		t.ForEach(func(k, v lua.LValue) {
			e.charge(L, 130)
			if inner, ok := v.(*lua.LTable); ok {
				v = copyOf(inner)
			}
			c.RawSet(k, v)
		})
		return c
	}
	defer func() { e.unseen = 0 }()
	L.Push(copyOf(L.CheckTable(1)))
	return 1
}
