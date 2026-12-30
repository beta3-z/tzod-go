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

func allocated() uint64 {
	sample := [1]metrics.Sample{{Name: "/gc/heap/allocs:bytes"}}
	metrics.Read(sample[:])
	return sample[0].Value.Uint64()
}

type watch struct {
	context.Context
	stop  context.CancelCauseFunc
	e     *Engine
	steps int
	began uint64
	hog   bool
}

func (w *watch) Done() <-chan struct{} {
	if w.steps++; w.steps%checkEvery == 0 {
		w.check()
	}
	return w.Context.Done()
}

func (w *watch) Err() error { return context.Cause(w.Context) }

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

func (e *Engine) watchCall() (done func()) {
	parent, stop := context.WithCancelCause(context.Background())
	ctx, cancel := context.WithTimeout(parent, callTimeout)
	e.watch = &watch{Context: ctx, stop: stop, e: e, began: allocated()}
	e.L.SetContext(e.watch)
	return func() {
		e.watch.check()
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

var (
	tableArray = fieldOf(reflect.TypeFor[lua.LTable](), "array").Index
	tableKeys  = fieldOf(reflect.TypeFor[lua.LTable](), "keys").Index
)

var (
	stackField  = fieldOf(reflect.TypeFor[lua.LState](), "reg")
	valuesField = fieldOf(stackField.Type.Elem(), "array")
)

func init() {
	if valuesField.Type != reflect.TypeFor[[]lua.LValue]() {
		panic("the stack of lua.LState has changed")
	}
}

func stack(L *lua.LState) []lua.LValue {
	registry := *(*unsafe.Pointer)(unsafe.Add(unsafe.Pointer(L), stackField.Offset))
	return *(*[]lua.LValue)(unsafe.Add(registry, valuesField.Offset))
}

func (e *Engine) size(limit int) int {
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
			const small = 64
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
				total += object
			}
			add(v.Env)
			add(v.Metatable)
		}
	}
	return total
}
