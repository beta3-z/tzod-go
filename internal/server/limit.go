package server

import (
	"net/netip"
	"sync"
	"time"

	"tzod/internal/sim"
)

const (
	spareConnections = 32
	maxPerAddress    = 8

	messageRate, messageBurst = 4 * sim.TickRate, 1024
	chatRate, chatBurst       = 1, 5
)

type gate struct {
	mu        sync.Mutex
	limit     int
	total     int
	byAddress map[netip.Prefix]int
}

func newGate(limit int) *gate { return &gate{limit: limit, byAddress: map[netip.Prefix]int{}} }

func (g *gate) enter(remote string) (joined, leave func(), ok bool) {
	from := addressKey(remote)
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.total >= g.limit || from.IsValid() && g.byAddress[from] >= maxPerAddress {
		return nil, nil, false
	}
	g.total++
	if from.IsValid() {
		g.byAddress[from]++
	}
	joined = sync.OnceFunc(func() {
		if !from.IsValid() {
			return
		}
		g.mu.Lock()
		defer g.mu.Unlock()
		if g.byAddress[from]--; g.byAddress[from] == 0 {
			delete(g.byAddress, from)
		}
	})
	leave = sync.OnceFunc(func() {
		joined()
		g.mu.Lock()
		defer g.mu.Unlock()
		g.total--
	})
	return joined, leave, true
}

func addressKey(remote string) netip.Prefix {
	ap, err := netip.ParseAddrPort(remote)
	if err != nil {
		return netip.Prefix{}
	}
	a := ap.Addr().Unmap().WithZone("")
	if a.IsLoopback() {
		return netip.Prefix{}
	}
	bits := 32
	if a.Is6() {
		bits = 64
	}
	p, _ := a.Prefix(bits)
	return p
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

func (b *bucket) leak(now time.Time) {
	if !b.last.IsZero() {
		b.used = max(0, b.used-now.Sub(b.last).Seconds()*b.rate)
	}
	b.last = now
}
