package sim

import (
	"math"
	"slices"
)

// Difficulty of a bot.
type Difficulty int

const (
	// Easy bots do not aim ahead of a moving target and only look for an item
	// when they have no weapon. They also shoot in short bursts. The
	// last version of the original made them harmless, and before 2019 they
	// were almost as dangerous as the others.
	Easy Difficulty = iota
	Medium
	Hard
)

const (
	botSight      = 40 * BlockSize
	botPathLimit  = 256 // blocks
	botAimSpeed   = 0.4 // how fast a mistake in aiming changes
	botMinTurnCos = 0.6967067

	easyBurst = 0.5 // seconds of shooting at a tank
	easyRest  = 3   // seconds before every burst, the first one too
)

type botGoal uint8

const (
	botWander botGoal = iota
	botPickup
	botAttack
)

type bot struct {
	difficulty Difficulty
	favorite   Kind
	goal       botGoal
	item       *Pickup
	target     *Body

	path          []Vec2
	progress      int
	progressAt    float64
	obstacles     []*Body // on the path, the nearest first
	backing       float32 // seconds to drive back
	stayAwayFrom  Vec2
	stayAwayRange float32

	offset, wantedOffset float32 // mistake in aiming
	burstAt              float64 // when an easy bot starts to shoot
}

// AddBot adds a player driven by the computer.
func (w *World) AddBot(nick, class, skin string, team int, difficulty Difficulty) *Player {
	p := w.AddPlayer(nick, class, skin, team)
	p.bot = &bot{difficulty: min(max(difficulty, Easy), Hard), progress: -1}
	return p
}

// IsBot reports whether the player is driven by the computer.
func (p *Player) IsBot() bool { return p.bot != nil }

// driveBots makes decisions for all bots. One of them per tick may also think
// over what to do next, because that takes a long path search.
func (w *World) driveBots() {
	alive := 0
	for _, p := range w.players {
		if p.bot != nil && p.tank != nil {
			alive++
		}
	}
	if alive == 0 {
		return
	}
	lucky := w.random() % alive
	for _, p := range w.players {
		if p.bot != nil && p.tank != nil {
			p.tank.tank.control = p.bot.think(w, p.tank, lucky == 0)
			lucky--
		}
	}
}

func (a *bot) onRespawn(w *World) {
	for i, k := range weaponKinds {
		if w.random()%(i+1) == 0 {
			a.favorite = k
		}
	}
	a.item, a.target = nil, nil
	a.clearPath()
}

func (a *bot) clearPath() {
	a.path, a.obstacles, a.progress, a.progressAt = nil, nil, -1, 0
}

func (a *bot) think(w *World, b *Body, plan bool) (c Control) {
	gun := b.tank.weapon
	if a.target != nil && a.target.dead {
		a.target = nil
	}
	if a.item != nil {
		if a.item.dead || !a.item.visible {
			a.item = nil
		} else if r := pickupRadius + b.radius(); a.item.Pos.Sub(b.Pos).Sqr() < r*r {
			c.Pickup = true
		}
	}
	if plan {
		a.plan(w, b)
	}
	a.drive(w, b, &c)

	if gun == nil {
		a.target, a.obstacles = nil, nil
	}
	switch {
	case a.target != nil && a.canHit(w, b, a.target):
		a.shoot(w, b, a.target, &c)
		a.stayAwayFrom, a.stayAwayRange = a.target.Pos, gun.weapon.spec.aim.near
	default:
		a.stayAwayFrom, a.stayAwayRange = Vec2{}, 0
		if len(a.obstacles) > 0 && a.canHit(w, b, a.obstacles[0]) {
			a.shoot(w, b, a.obstacles[0], &c)
		}
	}
	c.Light = a.difficulty == Easy || a.difficulty == Medium && a.target != nil
	return c
}

func (a *bot) canHit(w *World, b, target *Body) bool {
	if a.difficulty == Hard && b.tank.weapon.Kind == KindGauss {
		return true // it goes through walls
	}
	seen, _, _ := w.traceNearest(b, b.Pos, target.Pos.Sub(b.Pos))
	return seen == nil || seen == target
}

func (b *Body) wallPenalty() int {
	if b.tank.weapon == nil {
		return 0
	}
	return b.tank.weapon.weapon.wallPenalty()
}

func (a *bot) distance(w *World, b *Body, to Vec2) float32 {
	if !w.contains(to) {
		return -1
	}
	return w.field.findPath(b.Pos, b.Dir, to, botPathLimit, b.wallPenalty())
}

func (a *bot) goTo(w *World, b *Body, to Vec2) bool {
	length := a.distance(w, b, to)
	if length < 0 {
		return false
	}
	a.clearPath()
	path := w.field.trace(b.Pos, to, func(o *Body) {
		if a.difficulty != Easy && o.turret != nil && b.Team() != 0 && o.Team() == b.Team() {
			return
		}
		a.obstacles = append(a.obstacles, o)
	})
	slices.Reverse(a.obstacles)
	a.path = path
	if length == 0 {
		return false // already there
	}
	a.path = smoothPath(path)
	return true
}

// plan chooses between an enemy, an item and a random place.
func (a *bot) plan(w *World, b *Body) {
	var item *Pickup
	var itemRank float32
	if a.difficulty != Easy || b.tank.weapon == nil {
		item, itemRank = a.chooseItem(w, b)
	}
	target, targetRank := a.chooseTarget(w, b)
	a.target = target
	switch {
	case target != nil && targetRank > itemRank:
		a.goTo(w, b, target.Pos)
		a.item, a.goal = nil, botAttack
	case item != nil:
		if a.item != item && (a.goTo(w, b, item.Pos) || target == nil) {
			a.item = item
		}
		a.goal = botPickup
	default:
		a.item, a.goal = nil, botWander
		if len(a.path) == 0 {
			way := w.randomVec(sqrt(w.randomFloat(1)))
			if !a.goTo(w, b, w.clamp(b.Pos.Add(way.Mul(botSight)))) {
				a.clearPath()
			}
		}
	}
}

func (a *bot) chooseTarget(w *World, b *Body) (*Body, float32) {
	if b.tank.weapon == nil {
		return nil, 0
	}
	type candidate struct {
		body    *Body
		visible bool
	}
	var candidates []candidate
	for _, t := range slices.Backward(w.tanks) {
		if t == b || t.dead || t.Team() != 0 && t.Team() == b.Team() || b.Pos.Sub(t.Pos).Sqr() >= botSight*botSight {
			continue
		}
		seen, _, _ := w.traceNearest(b, b.Pos, t.Pos.Sub(b.Pos))
		candidates = append(candidates, candidate{t, seen == nil || seen == t})
	}
	var best *Body
	var bestRank float32
	for _, c := range candidates {
		var length float32
		if c.visible {
			length = c.body.Pos.Sub(b.Pos).Len() / BlockSize
		} else if length = a.distance(w, b, c.body.Pos); length < 0 {
			continue
		}
		rank := 1 + b.Health/b.HealthMax - c.body.Health/c.body.HealthMax - length/botPathLimit
		if rank > bestRank {
			best, bestRank = c.body, rank
		}
	}
	return best, bestRank
}

// chooseItem compares the current goal with one random item around.
func (a *bot) chooseItem(w *World, b *Body) (*Pickup, float32) {
	var items []*Pickup
	reach := float32(botSight)
	x0, y0 := floorInt((b.Pos.X-reach)/cellSize-0.5), floorInt((b.Pos.Y-reach)/cellSize-0.5)
	x1, y1 := floorInt((b.Pos.X+reach)/cellSize+0.5), floorInt((b.Pos.Y+reach)/cellSize+0.5)
	for y := max(y0, w.cellTop); y <= min(y1, w.cellTop+w.cellRow-1); y++ {
		for x := max(x0, w.cellLeft); x <= min(x1, w.cellLeft+w.cellCols-1); x++ {
			for _, p := range slices.Backward(w.itemCells[w.cellIndex(x, y)]) {
				if p.Visible() && b.Pos.Sub(p.Pos).Sqr() < reach*reach {
					items = append(items, p)
				}
			}
		}
	}
	if len(items) == 0 {
		return nil, 0
	}
	var best *Pickup
	var bestRank float32
	for _, p := range [2]*Pickup{a.item, items[w.random()%len(items)]} {
		if p == nil || p.attached {
			continue
		}
		length := a.distance(w, b, p.Pos)
		if length < 0 {
			continue
		}
		rank := w.itemRank(p, b) - length/botPathLimit
		if gun := b.tank.weapon; p.Kind == a.favorite && gun != nil && gun.Kind != a.favorite && gun.weapon.booster == nil {
			rank += 0.5
		}
		if rank > bestRank {
			best, bestRank = p, rank
		}
	}
	return best, bestRank
}

// itemRank tells how much the tank needs an item.
func (w *World) itemRank(p *Pickup, b *Body) float32 {
	gun := b.tank.weapon
	switch p.Kind {
	case KindMine:
		return 0
	case KindHealth:
		if b.Health < b.HealthMax {
			return b.Health / b.HealthMax
		}
		return 0
	case KindShield:
		return 1
	case KindShock:
		t := w.shockTarget(p, b)
		if t == nil || t.Team() != 0 && t.Team() == b.Team() {
			return 0
		}
		return 1
	case KindBooster:
		switch {
		case gun == nil:
			return 0
		case gun.weapon.booster != nil:
			return 0.1
		}
		return 1
	}
	var bonus float32
	if p.weapon.booster != nil {
		bonus = 0.5
	}
	if gun == nil {
		return 1 + bonus
	}
	if gun.weapon.booster != nil {
		return 0
	}
	return bonus
}

func (a *bot) shoot(w *World, b, target *Body, c *Control) {
	const dt = Step
	if target.tank != nil {
		diff := a.wantedOffset - a.offset
		if botAimSpeed*dt >= abs(diff) {
			a.offset = a.wantedOffset
			d := float32(0.5)
			switch a.difficulty {
			case Medium:
				d *= target.dyn.lv.Len()/target.maxSpeed()/2 + 0.5
			case Hard:
				d = 0
			}
			a.wantedOffset = 0
			if d > 0 {
				a.wantedOffset = w.randomFloat(d) - d*0.5
			}
		} else {
			a.offset += diff * dt * botAimSpeed / abs(diff)
		}
	} else {
		a.offset, a.wantedOffset = 0, 0
	}

	gun := b.tank.weapon
	spec := &gun.weapon.spec.aim
	at := target.Pos
	if spec.speed > 0 && a.difficulty > Easy && target.tank != nil {
		at, _ = w.outstrip(b.Pos, spec.speed, target.Pos, target.dyn.lv)
	}
	attack := target.Pos.Sub(b.Pos).Len() > spec.critical
	if a.difficulty == Easy && target.tank != nil {
		if w.time >= a.burstAt+easyBurst {
			a.burstAt = w.time + easyRest
		}
		attack = attack && w.time >= a.burstAt
	}

	dir := at.Sub(b.Pos).Norm()
	if dir == (Vec2{}) {
		c.Attack, c.RotateWeapon, c.WeaponAngle = attack, false, 0
		return
	}
	dir = dir.Rotate(Direction(a.offset))
	c.Attack = attack && dir.Dot(gun.Dir) >= spec.maxAngle
	c.RotateWeapon = true
	relative := Vec2{dir.X*b.Dir.X + dir.Y*b.Dir.Y, dir.Y*b.Dir.X - dir.X*b.Dir.Y}
	c.WeaponAngle = relative.Angle() - b.dyn.spinup()
}

// drive follows the path and avoids obstacles.
func (a *bot) drive(w *World, b *Body, c *Control) {
	const dt = Step
	a.obstacles = slices.DeleteFunc(a.obstacles, func(o *Body) bool { return o.dead })
	var arrival Vec2
	brake := b.braking()

	if len(a.path) > 0 {
		index, projection, offset := nearPath(a.path, b.Pos)
		if index > a.progress {
			a.progress, a.progressAt = index, w.time
		}
		look := 2 * b.dyn.brakingLength(b.maxSpeed())
		at := index
		if offset > 0 {
			at--
			offset -= a.path[index].Sub(a.path[at]).Len()
		}
		offset += min(b.Pos.Sub(projection).Len(), look)
		for ; ; at++ {
			if at+1 == len(a.path) {
				arrival = a.path[at]
				break
			}
			d := a.path[at].Sub(a.path[at+1])
			length := d.Len()
			if offset+length < look {
				offset += length
				continue
			}
			arrival = a.path[at+1].Add(d.Mul(1 - (look-offset)/length))
			break
		}
		if index+1 == len(a.path) && projection.Sub(b.Pos).Sqr() < BlockSize*BlockSize/16 {
			a.clearPath()
		}
	}
	c.RotateWeapon, c.WeaponAngle = true, 0

	if brake.Sqr() > 0 {
		nearest := float32(-1)
		var where, normal Vec2
		for i, angle := range [3]float32{math.Pi / 4, 0, -math.Pi / 4} {
			start := b.Pos.Add(b.Dir.Rotate(Direction(angle)).Mul(b.radius()))
			way := brake
			if i == 1 {
				way = brake.Mul(2)
			}
			o, hit, n := w.traceNearest(b, start, way)
			if o == nil {
				continue
			}
			if i == 1 && hit.Sub(b.Pos).Len() < b.radius() {
				a.backing = 0.5
			}
			if d := hit.Sub(start).Sqr(); nearest < 0 || d < nearest {
				nearest, where, normal = d, hit, n
			}
		}
		if nearest > 0 {
			side := normal.Sub(b.Dir.Mul(normal.Dot(b.Dir))).Norm()
			arrival = where.Add(side.Add(normal).Norm().Mul(1.4142 * b.radius()))
		}
	}

	if d := a.stayAwayFrom.Sub(arrival); d.Len() < a.stayAwayRange {
		if d.Len() < 1 {
			d = b.Dir.Neg()
		}
		arrival = a.stayAwayFrom.Sub(d.Norm().Mul(a.stayAwayRange))
	}

	if left := b.Pos.Sub(arrival).Sqr(); left > BlockSize*BlockSize/16 {
		if a.backing > 0 {
			a.progressAt = w.time
			c.Gas = -1
		} else {
			c.Steering = arrival.Sub(b.Pos).Norm()
			if left > brake.Sqr() && c.Steering.Dot(b.Dir) > botMinTurnCos {
				c.Gas = 1
			}
		}
	}
	a.backing -= dt
	if a.backing <= 0 && w.time-a.progressAt > 0.6 {
		a.backing = w.randomFloat(0.5) // stuck
	}
}
