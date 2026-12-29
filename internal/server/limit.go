package server

import (
	"net/netip"
	"sync"
	"time"

	"tzod/internal/sim"
)

const (
	spareConnections = 32 // above the number of players, for those who are joining
	maxPerAddress    = 8  // joining at once; players are not counted, many may share an address

	// An honest client sends one input per tick, and many at once after a
	// stall of the network.
	messageRate, messageBurst = 4 * sim.TickRate, 1024
	chatRate, chatBurst       = 1, 5
)

// gate limits the number of connections. Without it strangers could hold many
// of them open before saying hello.
type gate struct {
	mu        sync.Mutex
	limit     int
	total     int
	byAddress map[netip.Prefix]int
}

func newGate(limit int) *gate { return &gate{limit: limit, byAddress: map[netip.Prefix]int{}} }

// enter lets a connection in, or returns false if there are too many of them.
// Call joined when it belongs to a player and leave when it ends.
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

// addressKey returns what one stranger is likely to own: an IPv4 address or an
// IPv6 network. It is not valid for this computer, where a proxy may run.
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
	p, _ := a.Prefix(bits) // the number of bits is correct
	return p
}

// bucket limits how often something happens.
type bucket struct {
	rate, burst float64 // per second, at once
	used        float64
	last        time.Time
}

// allow reports whether it may happen now.
func (b *bucket) allow(now time.Time) bool {
	b.leak(now)
	if b.used+1 > b.burst {
		return false
	}
	b.used++
	return true
}

// delay counts one more and returns how long to wait after it.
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
