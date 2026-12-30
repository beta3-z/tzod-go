package sim

type heap[K int | float64, T any] struct {
	items []heapItem[K, T]
}

type heapItem[K int | float64, T any] struct {
	key   K
	value T
}

func (h *heap[K, T]) len() int    { return len(h.items) }
func (h *heap[K, T]) clear()      { clear(h.items); h.items = h.items[:0] }
func (h *heap[K, T]) top() (K, T) { return h.items[0].key, h.items[0].value }

func (h *heap[K, T]) push(key K, value T) {
	h.items = append(h.items, heapItem[K, T]{key, value})
	h.up(len(h.items) - 1)
}

func (h *heap[K, T]) up(i int) {
	x := h.items[i]
	for i > 0 {
		parent := (i - 1) / 2
		if h.items[parent].key <= x.key {
			break
		}
		h.items[i] = h.items[parent]
		i = parent
	}
	h.items[i] = x
}

func (h *heap[K, T]) pop() {
	n := len(h.items)
	hole := 0
	for 2*hole+1 < n {
		child := 2*hole + 1
		if child+1 < n && h.items[child].key > h.items[child+1].key {
			child++
		}
		h.items[hole] = h.items[child]
		hole = child
	}
	last := n - 1
	if hole != last {
		h.items[hole] = h.items[last]
		h.up(hole)
	}
	h.items[last] = heapItem[K, T]{}
	h.items = h.items[:last]
}

type timer struct{ run func() }

func (t *timer) cancel() {
	if t != nil {
		t.run = nil
	}
}

func (w *World) after(seconds float32, run func()) *timer {
	t := &timer{run: run}
	w.timers.push(w.time+float64(seconds), t)
	return t
}

func (w *World) runTimers(until float64) {
	for w.timers.len() > 0 {
		at, t := w.timers.top()
		if at >= until {
			return
		}
		w.time = at
		w.timers.pop()
		if run := t.run; run != nil {
			t.run = nil
			run()
		}
	}
}
