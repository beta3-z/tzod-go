// Command tzod-probe joins a server with several random drivers and reports
// what it receives. It is a tool to check a server without the graphics.
package main

import (
	"context"
	"flag"
	"fmt"
	"math"
	"math/rand/v2"
	"os"
	"sync"
	"time"

	"tzod/internal/netclient"
	"tzod/internal/protocol"
	"tzod/internal/sim"
)

func main() {
	url := flag.String("url", "ws://localhost:8080/ws", "server address")
	bots := flag.Int("bots", 4, "number of drivers")
	duration := flag.Duration("time", 10*time.Second, "how long to play")
	flag.Parse()

	var wg sync.WaitGroup
	errs := make([]error, *bots)
	for i := range *bots {
		wg.Go(func() { errs[i] = play(*url, i, *duration) })
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	}
}

func play(url string, n int, duration time.Duration) error {
	ctx := context.Background()
	c, err := netclient.Dial(ctx, url, os.Getenv("TZOD_PASSWORD"), protocol.Hello{Nick: fmt.Sprintf("probe-%d", n)})
	if err != nil {
		return fmt.Errorf("driver %d: %w", n, err)
	}
	defer c.Close()

	var sent, acked uint32
	var snapshots, bytes, removed int
	var distance float64
	var last *sim.Vec2
	var latency, worst time.Duration
	sentAt := map[uint32]time.Time{}
	start := time.Now()
	for time.Since(start) < duration {
		m, err := c.Read(ctx)
		if err != nil {
			return fmt.Errorf("driver %d: %w", n, err)
		}
		bytes += len(protocol.Encode(m))
		s, ok := m.(*protocol.Snapshot)
		if !ok {
			continue
		}
		snapshots++
		removed += len(s.Removed)
		if at, ok := sentAt[s.InputSeq]; ok && s.InputSeq > acked {
			acked = s.InputSeq
			latency += time.Since(at)
			worst = max(worst, time.Since(at))
			delete(sentAt, acked)
		}
		alive := false
		for _, b := range s.Bodies {
			if b.PlayerID == c.Welcome.PlayerID {
				alive = true
				if last != nil {
					distance += float64(b.Pos.Sub(*last).Len())
				}
				last = &b.Pos
			}
		}
		if !alive {
			last = nil
		}
		if snapshots%15 == 1 {
			sent++
			sentAt[sent] = time.Now()
			in := protocol.Input{Seq: sent, Control: sim.Control{Steering: sim.Direction(rand.Float32() * 2 * math.Pi), Gas: 1, Attack: true, RotateWeapon: true, WeaponAngle: rand.Float32() * 6}}
			if err := c.SendInput(ctx, in); err != nil {
				return fmt.Errorf("driver %d: %w", n, err)
			}
		}
	}
	seconds := time.Since(start).Seconds()
	fmt.Printf("driver %d: map %s, %.1f snapshots/s, %.1f KB/s, drove %.0f px, saw %d removals, input answered in %v (worst %v)\n",
		n, c.Welcome.Map, float64(snapshots)/seconds, float64(bytes)/seconds/1024, distance, removed,
		(latency / time.Duration(max(acked, 1))).Round(time.Millisecond), worst.Round(time.Millisecond))
	return nil
}
