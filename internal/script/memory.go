package script

import (
	"context"
	"errors"
	"reflect"
	"runtime/metrics"
	"time"
	"unsafe"

	lua "github.com/yuin/gopher-lua"
)

// The interpreter does not count its memory. Everything that scripts keep can be
// reached from their global variables, the queue and the stack, so the size of
// one engine is found by walking there. This is slow, so it is done only after
// a lot of memory has been allocated. The runtime counts that for the whole
// process: other matches may cause an extra walk, but not change its result.

// allocated returns how much the process has allocated since its start.
func allocated() uint64 {
	sample := [1]metrics.Sample{{Name: "/gc/heap/allocs:bytes"}}
	metrics.Read(sample[:])
	return sample[0].Value.Uint64()
}

// watch is the context of a call. The interpreter asks for Done before every
// instruction, which is a good place to check the memory.
type watch struct {
	context.Context
	stop  context.CancelCauseFunc
	e     *Engine
	steps int
	began uint64 // allocated before the call or the last walk
	hog   bool   // has broken the quota
}

func (w *watch) Done() <-chan struct{} {
	if w.steps++; w.steps%checkEvery == 0 {
		w.check()
	}
	return w.Context.Done()
}

// Err tells the reason, it is shown in the log.
func (w *watch) Err() error { return context.Cause(w.Context) }

// check walks through the memory of the engine if it is time to. Walks take at
// most a quarter of the time, even if other matches allocate a lot.
func (w *watch) check() {
	now := allocated()
	if w.e.grown+now-w.began < memoryQuota/2 {
		return
	}
	start := time.Now()
	if start.Before(w.e.nextWalk) && w.e.own < memoryQuota/2 {
		return
	}
	w.e.grown, w.e.own, w.began = 0, 0, now
	if w.e.size(memoryQuota) > memoryQuota {
		w.hog = true
		w.stop(errMemory)
	}
	w.e.nextWalk = time.Now().Add(3 * time.Since(start))
}

// watchCall prepares the limits of a call. The returned function removes them
// and stops the scripts for good if they are hopeless.
func (e *Engine) watchCall() (done func()) {
	parent, stop := context.WithCancelCause(context.Background())
	ctx, cancel := context.WithTimeout(parent, callTimeout)
	e.watch = &watch{Context: ctx, stop: stop, e: e, began: allocated()}
	e.L.SetContext(e.watch)
	return func() {
		e.watch.check() // a short call may not have reached it
		cause, hog := context.Cause(ctx), e.watch.hog
		cancel()
		stop(nil)
		e.L.RemoveContext()
		e.grown += allocated() - e.watch.began
		e.watch = nil
		switch {
		case hog:
			e.stop(errMemory)
		case errors.Is(cause, context.DeadlineExceeded) && e.tooSlow(time.Now()):
			e.stop(errTimeouts)
		}
	}
}

// tooSlow counts a call that has run out of time. A busy computer may cause a
// few of them, so only many in a short time matter.
func (e *Engine) tooSlow(now time.Time) bool {
	recent := e.timeouts[:0]
	for _, t := range e.timeouts {
		if now.Sub(t) < timeoutWindow {
			recent = append(recent, t)
		}
	}
	e.timeouts = append(recent, now)
	return len(e.timeouts) >= maxTimeouts
}

// charge is called by functions that take memory by themselves, without the
// interpreter. It stops them if they have broken the limits. They must set
// e.unseen to zero when their result is on the stack.
func (e *Engine) charge(L *lua.LState, bytes int) {
	const often = 1 << 20
	e.unseen += bytes
	e.own += bytes
	if e.charged += bytes; e.charged < often || e.watch == nil {
		return
	}
	e.charged = 0
	e.watch.check()
	if err := e.watch.Err(); err != nil {
		L.RaiseError("%s", err)
	}
}

func fieldOf(t reflect.Type, name string) reflect.StructField {
	f, ok := t.FieldByName(name)
	if !ok {
		panic(t.String() + " has changed: no " + name)
	}
	return f
}

// A table may hold a lot of empty places, only their capacity tells that.
var (
	tableArray = fieldOf(reflect.TypeFor[lua.LTable](), "array").Index
	tableKeys  = fieldOf(reflect.TypeFor[lua.LTable](), "keys").Index
)

// The interpreter does not show its stack, so its place is found here.
var (
	stackField  = fieldOf(reflect.TypeFor[lua.LState](), "reg")
	valuesField = fieldOf(stackField.Type.Elem(), "array")
)

func init() {
	if valuesField.Type != reflect.TypeFor[[]lua.LValue]() {
		panic("the stack of lua.LState has changed")
	}
}

// stack returns all the values on the stack, also those that are not used any
// more but still take memory.
func stack(L *lua.LState) []lua.LValue {
	registry := *(*unsafe.Pointer)(unsafe.Add(unsafe.Pointer(L), stackField.Offset))
	return *(*[]lua.LValue)(unsafe.Add(registry, valuesField.Offset))
}

// size estimates how much memory the scripts use. It gives up above the limit.
func (e *Engine) size(limit int) int {
	// Sizes of the structures of the interpreter, a bit rounded up.
	const table, item, entry, function, upvalue, data, object = 160, 24, 130, 100, 80, 80, 1000
	total := e.unseen
	type text struct {
		start  *byte
		length int
	}
	seen := map[any]struct{}{}
	var queue []lua.LValue
	first := func(p any) bool {
		if _, ok := seen[p]; ok {
			return false
		}
		seen[p] = struct{}{}
		return true
	}
	add := func(v lua.LValue) {
		switch v := v.(type) {
		case lua.LString:
			const small = 64 // is counted every time
			if len(v) <= small || first(text{unsafe.StringData(string(v)), len(v)}) {
				total += 16 + len(v)
			}
		case *lua.LTable:
			if v != nil && first(v) {
				queue = append(queue, v)
			}
		case *lua.LFunction:
			if v != nil && first(v) {
				queue = append(queue, v)
			}
		case *lua.LUserData:
			if v != nil && first(v) {
				queue = append(queue, v)
			}
		}
	}
	var addProto func(p *lua.FunctionProto)
	addProto = func(p *lua.FunctionProto) {
		if p == nil || !first(p) {
			return
		}
		total += 300 + 40*len(p.Code)
		for _, c := range p.Constants {
			add(c)
		}
		for _, inner := range p.FunctionPrototypes {
			addProto(inner)
		}
	}

	add(e.L.G.Global)
	add(e.L.G.Registry)
	add(e.L.Env)
	add(e.L.GetMetatable(lua.LString("")))
	for _, d := range e.queue {
		add(d.run)
	}
	for _, v := range stack(e.L) {
		add(v)
	}
	for len(queue) > 0 && total <= limit {
		v := queue[len(queue)-1]
		queue = queue[:len(queue)-1]
		switch v := v.(type) {
		case *lua.LTable:
			fields := reflect.ValueOf(v).Elem()
			total += table + item*fields.FieldByIndex(tableArray).Cap() + entry*fields.FieldByIndex(tableKeys).Cap()
			add(v.Metatable)
			v.ForEach(func(key, value lua.LValue) {
				add(key)
				add(value)
			})
		case *lua.LFunction:
			total += function + upvalue*len(v.Upvalues)
			add(v.Env)
			addProto(v.Proto)
			for _, u := range v.Upvalues {
				if u != nil {
					add(u.Value())
				}
			}
		case *lua.LUserData:
			total += data
			if v.Value != nil {
				total += object // maybe only the script remembers it
			}
			add(v.Env)
			add(v.Metatable)
		}
	}
	return total
}
