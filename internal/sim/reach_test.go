package sim

import (
	"math"
	"testing"
)

const (
	reachStep  = 4
	reachTurns = 6
)

type reach struct {
	w      *World
	half   Vec2
	solid  map[[2]int][]*Body
	cols   int
	rows   int
	seen   []bool
	failed []bool
}

func newReach(w *World, half Vec2) *reach {
	r := &reach{w: w, half: half, solid: map[[2]int][]*Body{}}
	r.cols, r.rows = int(w.right-w.left)/reachStep+1, int(w.bottom-w.top)/reachStep+1
	r.seen, r.failed = make([]bool, r.cols*r.rows*reachTurns), make([]bool, r.cols*r.rows*reachTurns)
	for _, b := range w.bodies {
		if b.Kind == KindConcrete || b.Kind == KindWater {
			cell := [2]int{floorInt(b.Pos.X / BlockSize), floorInt(b.Pos.Y / BlockSize)}
			r.solid[cell] = append(r.solid[cell], b)
		}
	}
	return r
}

func (r *reach) pos(x, y int) Vec2 {
	return Vec2{r.w.left + float32(x*reachStep), r.w.top + float32(y*reachStep)}
}

func (r *reach) fits(pos, dir Vec2) bool {
	half := r.half
	size := Vec2{abs(dir.X)*half.X + abs(dir.Y)*half.Y, abs(dir.Y)*half.X + abs(dir.X)*half.Y}
	low, high := pos.Sub(size), pos.Add(size)
	if low.X < r.w.left || low.Y < r.w.top || high.X > r.w.right || high.Y > r.w.bottom {
		return false
	}
	for x := floorInt(low.X/BlockSize) - 1; x <= floorInt(high.X/BlockSize)+1; x++ {
		for y := floorInt(low.Y/BlockSize) - 1; y <= floorInt(high.Y/BlockSize)+1; y++ {
			for _, b := range r.solid[[2]int{x, y}] {
				if o, hit := b.intersectRect(half, pos, dir); hit && o.depth > 0.01 {
					return false
				}
			}
		}
	}
	return true
}

func (r *reach) from(start Vec2) {
	var open [][3]int
	try := func(x, y, turn int) {
		turn = (turn + reachTurns) % reachTurns
		if x < 0 || y < 0 || x >= r.cols || y >= r.rows {
			return
		}
		i := (y*r.cols+x)*reachTurns + turn
		if r.seen[i] || r.failed[i] {
			return
		}
		if !r.fits(r.pos(x, y), Direction(float32(turn)*math.Pi/2/reachTurns)) {
			r.failed[i] = true
			return
		}
		r.seen[i] = true
		open = append(open, [3]int{x, y, turn})
	}
	for turn := range reachTurns {
		try(int((start.X-r.w.left)/reachStep), int((start.Y-r.w.top)/reachStep), turn)
	}
	for len(open) > 0 {
		at := open[len(open)-1]
		open = open[:len(open)-1]
		x, y, turn := at[0], at[1], at[2]
		for dx := -1; dx <= 1; dx++ {
			for dy := -1; dy <= 1; dy++ {
				try(x+dx, y+dy, turn)
			}
		}
		try(x, y, turn+1)
		try(x, y, turn-1)
	}
}

func (r *reach) near(at Vec2, distance float32) bool {
	n := int(distance/reachStep) + 1
	cx, cy := int((at.X-r.w.left)/reachStep), int((at.Y-r.w.top)/reachStep)
	for x := max(0, cx-n); x <= min(r.cols-1, cx+n); x++ {
		for y := max(0, cy-n); y <= min(r.rows-1, cy+n); y++ {
			if r.pos(x, y).Sub(at).Sqr() >= distance*distance {
				continue
			}
			for turn := range reachTurns {
				if r.seen[(y*r.cols+x)*reachTurns+turn] {
					return true
				}
			}
		}
	}
	return false
}

func TestTanksReachEverythingOnMaps(t *testing.T) {
	walledIn := map[string]Vec2{"TaranBattle (by Chaplin)": {36 * BlockSize, 29 * BlockSize}}
	for _, name := range allMaps(t) {
		for class, size := range tankClasses {
			half := Vec2{size.length / 2, size.width / 2}
			touch := half.Len() + pickupRadius
			t.Run(name+"/"+class, func(t *testing.T) {
				t.Parallel()
				w := loadWorld(t, name)
				r := newReach(w, half)
				r.from(w.spawns[0].Pos)
				cell := func(p Vec2) [2]int {
					return [2]int{floorInt((p.X - w.left) / BlockSize), floorInt((p.Y - w.top) / BlockSize)}
				}
				for _, s := range w.spawns {
					if !r.near(s.Pos, 2*reachStep) {
						t.Errorf("no way to the respawn point at %v", cell(s.Pos))
					}
				}
				for _, p := range w.pickups {
					if at := p.Pos.Sub(Vec2{w.left, w.top}); !r.near(p.Pos, touch) && at != walledIn[name] {
						t.Errorf("no way to %s at %v", p.Kind.Class(), cell(p.Pos))
					}
				}
			})
		}
	}
}
