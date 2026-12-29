package client

import (
	"math"
	"sync"
	"testing"
	"time"

	"tzod/internal/mapfile"
	"tzod/internal/server"
	"tzod/internal/sim"
)

// arm is a script that gives a weapon to the first player and reports its shots.
type arm struct {
	w       *sim.World
	class   string
	boosted bool
	shot    func(tank sim.Vec2, p *sim.Projectile)
	seen    map[uint32]bool
}

func (s arm) Step() {
	pl := s.w.Players()[0]
	tank := pl.Tank()
	if tank == nil {
		return
	}
	st := tank.State()
	give := func(c string) {
		o, err := s.w.Create(c, tank.Pos)
		if err != nil {
			panic(err)
		}
		s.w.Equip(tank, o.(*sim.Pickup))
	}
	if st.Weapon == 0 {
		give(s.class)
	} else if s.boosted && st.Flags&sim.FlagBooster == 0 {
		give("pu_booster")
	}
	for _, p := range s.w.Projectiles() {
		if p.Kind == sim.KindFireSpark {
			if d := p.Pos.Sub(tank.Pos).Len(); d > 290 && d < 312 && !s.seen[p.ID] {
				s.seen[p.ID] = true
				q := *p
				q.Dir = sim.Direction(0.7)
				s.shot(tank.Pos, &q)
			}
			continue
		}
		if !s.seen[p.ID] && p.Pos.Sub(tank.Pos).Len() > 90 {
			s.seen[p.ID] = true // a splinter
		}
		if !s.seen[p.ID] {
			s.seen[p.ID] = true
			s.shot(tank.Pos, p)
		}
	}
}
func (arm) TakeMessages() []string { return nil }
func (arm) Close()                 {}

// TestShotsStayInCircle shoots every weapon on a real server and measures how far
// from the mouse the shots pass.
func TestShotsStayInCircle(t *testing.T) {
	for _, class := range []string{"weap_rockets", "weap_autocannon", "weap_cannon", "weap_plazma", "weap_gauss", "weap_ram", "weap_bfg", "weap_ripper", "weap_minigun", "weap_zippo"} {
		for _, boosted := range []bool{false, true} {
			name := class
			if boosted {
				name += "+"
			}
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				const at, far = 0.7, 300
				var mu sync.Mutex
				var miss float32
				shots, out := 0, 0
				var a aim
				var lo, hi float32 = 1e9, 0
				cfg := server.Config{Seed: 4, StartScripts: func(w *sim.World, _ *mapfile.Map) (server.Scripts, error) {
					return arm{w, class, boosted, func(tank sim.Vec2, p *sim.Projectile) {
						mu.Lock()
						defer mu.Unlock()
						if a.weapon == 0 {
							return
						}
						target := tank.Add(sim.Direction(at).Mul(far)).Sub(p.Pos)
						m := float32(math.Abs(float64(target.X*p.Dir.Y - target.Y*p.Dir.X)))
						shots++
						miss = max(miss, m)
						if m > a.radius+0.1 {
							out++
						}
					}, map[uint32]bool{}}, nil
				}}
				n := 0
				playSession(t, cfg, 30*time.Millisecond, 5*time.Second, func(g *game, c *sim.Control) {
					if !g.alive || g.own.Weapon == 0 {
						return
					}
					n++
					mu.Lock()
					a.step(g.ownNow(), far)
					if n > 60 {
						lo, hi = min(lo, a.radius), max(hi, a.radius)
					}
					mu.Unlock()
					c.RotateWeapon = true
					c.WeaponAngle = at - g.own.Dir.Angle() - g.predictor.Spinup()
					c.Attack = n > 60
				})
				mu.Lock() // the server may be finishing its last step
				defer mu.Unlock()
				t.Logf("circle %.1f to %.1f, %d shots, the worst miss %.1f, outside %d", lo, hi, shots, miss, out)
				if shots == 0 && class != "weap_ram" || out*20 > shots {
					t.Errorf("%d of %d shots are outside", out, shots)
				}
			})
		}
	}
}
