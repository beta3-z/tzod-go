package server

import (
	"net/netip"
	"sync"
	"time"

	"tzod/internal/sim"
)

const (
	messageRate, messageBurst = 4 * sim.TickRate, 1024
	chatRate, chatBurst       = 1, 5
)

type place struct {
	prefix netip.Prefix
	free   bool
}

func placeOf(a netip.Addr) place {
	a = a.Unmap().WithZone("")
	bits := 32
	if a.Is6() {
		bits = 64
	}
	prefix, _ := a.Prefix(bits)
	return place{prefix: prefix}
}

type gate struct {
	mu                sync.Mutex
	limit, perAddress int
	total             int
	byAddress         map[netip.Prefix]int
}

func newGate(limit, perAddress int) *gate {
	return &gate{limit: limit, perAddress: perAddress, byAddress: map[netip.Prefix]int{}}
}

func (g *gate) enter(from place) (leave func(), ok bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.limit > 0 && g.total >= g.limit || g.perAddress > 0 && !from.free && g.byAddress[from.prefix] >= g.perAddress {
		return nil, false
	}
	g.total++
	if !from.free {
		g.byAddress[from.prefix]++
	}
	return sync.OnceFunc(func() {
		g.mu.Lock()
		defer g.mu.Unlock()
		g.total--
		if from.free {
			return
		}
		if g.byAddress[from.prefix]--; g.byAddress[from.prefix] == 0 {
			delete(g.byAddress, from.prefix)
		}
	}), true
}

type rates struct {
	mu          sync.Mutex
	rate, burst float64
	most        int
	byAddress   map[netip.Prefix]*bucket
}

func newRates(rate, burst float64, most int) *rates {
	return &rates{rate: rate, burst: burst, most: most, byAddress: map[netip.Prefix]*bucket{}}
}

func (r *rates) allow(from place, now time.Time) bool {
	if from.free {
		return true
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	b := r.byAddress[from.prefix]
	if b == nil {
		if len(r.byAddress) >= r.most {
			r.forget(now)
		}
		b = &bucket{rate: r.rate, burst: r.burst}
		r.byAddress[from.prefix] = b
	}
	return b.allow(now)
}

func (r *rates) forget(now time.Time) {
	var quietest netip.Prefix
	least := r.burst + 1
	for prefix, b := range r.byAddress {
		used := b.left(now)
		if used == 0 {
			delete(r.byAddress, prefix)
		} else if used < least {
			quietest, least = prefix, used
		}
	}
	if len(r.byAddress) >= r.most {
		delete(r.byAddress, quietest)
	}
}

type bucket struct {
	rate, burst float64
	used        float64
	last        time.Time
}

func (b *bucket) allow(now time.Time) bool {
	b.leak(now)
	if b.used+1 > b.burst {
		return false
	}
	b.used++
	return true
}

func (b *bucket) delay(now time.Time) time.Duration {
	b.leak(now)
	b.used++
	return time.Duration(max(0, b.used-b.burst) / b.rate * float64(time.Second))
}

func (b *bucket) leak(now time.Time) { b.used, b.last = b.left(now), now }

func (b *bucket) left(now time.Time) float64 {
	if b.last.IsZero() {
		return b.used
	}
	return max(0, b.used-now.Sub(b.last).Seconds()*b.rate)
}
