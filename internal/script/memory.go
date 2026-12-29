package script

import (
	"context"
	"errors"
	"reflect"
	"runtime"
	"runtime/metrics"
	"time"
	"unsafe"

	lua "github.com/yuin/gopher-lua"
)

// The interpreter does not count its memory, so it is done in two ways. During
// a call the heap of the process shows how much has been taken since the call
// began, including values that are only on the stack. Between calls everything
// that scripts keep can be reached from their global variables, so the exact
// size of one engine is known and other matches do not matter.

// heapUse returns how much the process uses now and how much it has allocated
// since its start.
func heapUse() (live, allocated uint64) {
	samples := [2]metrics.Sample{{Name: "/memory/classes/heap/objects:bytes"}, {Name: "/gc/heap/allocs:bytes"}}
	metrics.Read(samples[:])
	return samples[0].Value.Uint64(), samples[1].Value.Uint64()
}

// watch is the context of a call. The interpreter asks for Done before every
// instruction, which is a good place to check the memory.
type watch struct {
	context.Context
	stop    context.CancelCauseFunc
	steps   int
	limit   uint64 // of the live heap
	began   uint64 // allocated before the call
	checkAt uint64 // allocated, when it is time to look at the live heap
}

func (w *watch) Done() <-chan struct{} {
	if w.steps++; w.steps%checkEvery == 0 {
		w.check()
	}
	return w.Context.Done()
}

// Err tells the reason, it is shown in the log.
func (w *watch) Err() error { return context.Cause(w.Context) }

func (w *watch) check() {
	live, allocated := heapUse()
	if allocated < w.checkAt || live <= w.limit {
		return
	}
	w.checkAt = allocated + memoryQuota/2 // do not collect garbage too often
	runtime.GC()
	if live, _ := heapUse(); live > w.limit {
		w.stop(errMemory)
	}
}

// watchCall prepares the limits of a call. The returned function removes them
// and stops the scripts for good if they are hopeless.
func (e *Engine) watchCall() (done func()) {
	parent, stop := context.WithCancelCause(context.Background())
	ctx, cancel := context.WithTimeout(parent, callTimeout)
	live, allocated := heapUse()
	e.watch = &watch{Context: ctx, stop: stop, limit: live + memoryQuota, began: allocated}
	e.L.SetContext(e.watch)
	return func() {
		cause := context.Cause(ctx)
		cancel()
		stop(nil)
		e.L.RemoveContext()
		_, allocated := heapUse()
		e.grown += allocated - e.watch.began
		e.watch = nil
		switch {
		case errors.Is(cause, errMemory):
			e.stop(errMemory)
			return
		case errors.Is(cause, context.DeadlineExceeded) && e.tooSlow(time.Now()):
			e.stop(errTimeouts)
			return
		}
		if e.grown > memoryQuota/2 {
			e.grown = 0
			if e.size(memoryQuota) > memoryQuota {
				e.stop(errMemory)
			}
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
// interpreter. It stops them if they have broken the limits.
func (e *Engine) charge(L *lua.LState, bytes int) {
	const often = 1 << 20
	if e.charged += bytes; e.charged < often || e.watch == nil {
		return
	}
	e.charged = 0
	e.watch.check()
	if err := e.watch.Err(); err != nil {
		L.RaiseError("%s", err)
	}
}

func fieldOfTable(name string) []int {
	f, ok := reflect.TypeFor[lua.LTable]().FieldByName(name)
	if !ok {
		panic("lua.LTable has changed: no " + name)
	}
	return f.Index
}

// A table may hold a lot of empty places, only their capacity tells that.
var tableArray, tableKeys = fieldOfTable("array"), fieldOfTable("keys")

// size estimates how much memory the scripts keep. It gives up above the limit.
// It must be called between calls, when nothing is on the stack.
func (e *Engine) size(limit int) int {
	// Sizes of the structures of the interpreter, a bit rounded up.
	const table, item, entry, function, upvalue, data = 160, 24, 130, 100, 80, 80
	total := 0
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
			if len(v) <= small || first(unsafe.StringData(string(v))) {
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
			add(v.Env)
			add(v.Metatable)
		}
	}
	return total
}
