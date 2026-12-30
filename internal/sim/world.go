// Package sim is the game world: physics, tanks and rules. It knows nothing
// about graphics, sound and network, so the server can run it headless.
package sim

import (
	"cmp"
	"errors"
	"fmt"
	"math"
	"slices"

	"tzod/internal/mapfile"
)

const (
	// TickRate is the number of simulation steps per second.
	TickRate = 60
	// Step is the duration of one simulation step in seconds.
	Step = 1.0 / TickRate
	// BlockSize is the size of one map block.
	BlockSize = 32

	cellSize     = 4 * BlockSize // must be larger than any body
	maxBlocks    = 512
	respawnDelay = 2 // seconds
	// MaxTeam is the largest number of a team, 0 is no team.
	MaxTeam = 5
)

// Removed tells that a body has left the world.
type Removed struct {
	ID        uint32
	Kind      Kind
	Pos       Vec2
	Destroyed bool   // false when the owner has left the game
	By        uint32 // player who destroyed it, or 0
}

// Player takes part in the game. A player without a tank waits for respawn.
type Player struct {
	ID     uint32
	Nick   string
	Class  string
	Skin   string
	Team   int
	Score  int
	Deaths int

	// Local is set by a scenario for players driven by people.
	Local bool

	// Names of the player and the tank for scripts, and scripts to run.
	Name      string
	TankName  string
	OnDie     string
	OnRespawn string

	tank *Body
	bot  *bot
	left bool

	// projSerial is the number of the last projectile, for stable IDs of the
	// prediction. It goes on after a respawn: old projectiles may still fly.
	projSerial uint32
}

// Tank returns the tank of the player, or nil while the player is dead.
func (p *Player) Tank() *Body { return p.tank }

// SpawnPoint is a place where tanks appear.
type SpawnPoint struct {
	Name     string
	Pos, Dir Vec2
	Team     int
	dead     bool
}

// actor is anything that changes with time. The newest actors move first, as
// in the original.
type actor interface {
	step(w *World, dt float32)
	gone() bool
}

// World is one match. It is not safe for concurrent use.
type World struct {
	// Rules of the match. Zero means no limit.
	FragLimit int
	TimeLimit float32 // seconds

	tick   uint64
	time   float64
	seed   uint32
	nextID uint32
	mapIDs uint32 // smaller IDs belong to objects of the map
	timers heap[float64, *timer]

	left, top, right, bottom float32

	cellLeft, cellTop int
	cellCols, cellRow int
	cells             [][]*Body
	itemCells         [][]*Pickup

	bodies      map[uint32]*Body
	pickups     map[uint32]*Pickup
	names       map[string]any
	classes     map[string]tankClass // added by scripts
	actors      []actor
	movable     []*Body // in order of creation, as well as the lists below
	tanks       []*Body
	turrets     []*Body
	triggers    []*Trigger
	projectiles []*Projectile
	spawns      []*SpawnPoint
	players     []*Player

	field    *field
	lookout  lookout
	listener Listener
	endedAt  float64

	contacts  []contact
	crossings []crossing
	nearby    []*Body
	removed   []Removed
	events    []Event
	touched   map[uint32]struct{}
	ghost     bool // prediction: nobody gets hurt
	stepping  bool
}

// NewWorld builds a world from a map. Bodies placed on the map get the same IDs
// every time, so the server and clients can refer to them.
func NewWorld(m *mapfile.Map, seed uint32) (*World, error) {
	width, okW := m.Int("width")
	height, okH := m.Int("height")
	if !okW || !okH {
		return nil, errors.New("unknown map size")
	}
	if width < 1 || height < 1 || width > maxBlocks || height > maxBlocks {
		return nil, fmt.Errorf("unsupported map size %dx%d", width, height)
	}
	left, _ := m.Int("west_bound")
	top, _ := m.Int("north_bound")
	const maxOffset = 1 << 16
	if max(left, -left, top, -top) > maxOffset {
		return nil, fmt.Errorf("unsupported map offset %d,%d", left, top)
	}

	w := &World{
		seed:   seed,
		left:   float32(left * BlockSize),
		top:    float32(top * BlockSize),
		right:  float32((left + width) * BlockSize),
		bottom: float32((top + height) * BlockSize),
		bodies: map[uint32]*Body{}, pickups: map[uint32]*Pickup{}, names: map[string]any{}, classes: map[string]tankClass{},
		touched: map[uint32]struct{}{}, listener: noListener{}, endedAt: math.Inf(1),
		field: newField(left, top, width, height),
	}
	w.cellLeft, w.cellTop = floorInt(w.left/cellSize), floorInt(w.top/cellSize)
	w.cellCols = floorInt((w.right-1)/cellSize) - w.cellLeft + 1
	w.cellRow = floorInt((w.bottom-1)/cellSize) - w.cellTop + 1
	w.cells = make([][]*Body, w.cellCols*w.cellRow)
	w.itemCells = make([][]*Pickup, w.cellCols*w.cellRow)

	for i, o := range m.Objects {
		if err := w.place(uint32(i+1), o); err != nil {
			return nil, fmt.Errorf("object %d (%s): %w", i, o.Class(), err)
		}
	}
	w.nextID = uint32(len(m.Objects) + 1)
	w.mapIDs = w.nextID
	return w, nil
}

// place creates a body from a map object. Objects that are not supported yet
// are skipped, as unknown classes were in the original.
func (w *World) place(id uint32, o mapfile.Object) error {
	pos := Vec2{o.Float("x", 0), o.Float("y", 0)}
	const maxCoord = 1 << 22
	if !pos.finite() || max(abs(pos.X), abs(pos.Y)) > maxCoord {
		return fmt.Errorf("invalid position")
	}

	name := o.String("name")
	kind := kindNames[o.Class()]
	var b *Body
	switch {
	case kind == KindSpawnPoint:
		dir := Direction(o.Float("dir", 0))
		if !dir.finite() {
			return errors.New("invalid direction")
		}
		s := &SpawnPoint{Pos: pos, Dir: dir, Team: min(max(o.Int("team", 0), 0), MaxTeam)}
		w.spawns = append(w.spawns, s)
		w.SetName(s, name)
		return nil
	case kind == KindTrigger:
		t := &Trigger{
			ID: id, Pos: pos, Radius: o.Float("radius", 1), RadiusDelta: o.Float("radius_delta", 0),
			Team: o.Int("team", 0), Active: o.Int("active", 1) != 0,
			OnlyVisible: o.Int("only_visible", 0) != 0, OnlyHuman: o.Int("only_human", 0) != 0,
			OnEnter: o.String("on_enter"), OnLeave: o.String("on_leave"),
		}
		w.addTrigger(t)
		w.SetName(t, name)
		return nil
	case kind.isPickup():
		p := w.newPickup(id, kind, pos)
		p.respawnTime = max(0, o.Float("respawn_time", p.respawnTime))
		if !finite(p.respawnTime) {
			return errors.New("invalid respawn time")
		}
		p.OnPickup = o.String("on_pickup")
		w.addPickup(p)
		w.SetName(p, name)
		return nil
	case kind.IsTurret():
		dir, sight := o.Float("dir", 0), o.Float("sight_radius", turretSight)
		if !finite(dir) || !finite(sight) {
			return errors.New("invalid turret")
		}
		b = newTurret(kind, pos, dir)
		b.turret.team, b.turret.sight = min(max(o.Int("team", 0), 0), MaxTeam), sight
	case kind == KindBrick || kind == KindConcrete:
		b = newBody(kind, pos)
		// Some maps have the attribute name in quotes.
		b.Corner = max(0, o.Int("corner", o.Int(`"corner"`, 0))) % 5
		b.Style = max(0, o.Int("style", 0)) % 4
	case kind == KindWater:
		b = newBody(kind, pos)
	case kind == KindUserObject:
		b = newBody(kind, pos)
		b.Texture = o.String("texture")
	case kind == KindCrate:
		b = newBody(kind, pos)
		b.Dir = Direction(o.Float("rotation", 0))
		// Viscous friction is not stored in the map, crates do not have it.
		b.dyn = &dynamics{
			invMass:    o.Float("inv_m", 1),
			invInertia: o.Float("inv_i", 1),
			percussion: o.Float("percussion", 1),
			fragility:  o.Float("fragility", 1),
			dryX:       o.Float("Nx", 0),
			dryY:       o.Float("Ny", 0),
			dryW:       o.Float("Nw", 0),
		}
		d := b.dyn
		if !b.Dir.finite() || !finite(d.invMass+d.invInertia+d.percussion+d.fragility+d.dryX+d.dryY+d.dryW) {
			return errors.New("invalid physical properties")
		}
	default:
		return nil // decorations are the business of the client
	}

	b.HealthMax = o.Float("health_max", b.HealthMax)
	b.Health = min(o.Float("health", b.Health), b.HealthMax)
	b.OnDestroy, b.OnDamage = o.String("on_destroy"), o.String("on_damage")
	b.ID = id
	w.add(b)
	w.SetName(b, name)
	return nil
}

func (w *World) addTrigger(t *Trigger) {
	w.triggers = append(w.triggers, t)
	w.actors = append(w.actors, t)
}

func (w *World) add(b *Body) {
	w.bodies[b.ID] = b
	b.cell = w.cellAt(b.Pos)
	w.cells[b.cell] = append(w.cells[b.cell], b)
	if b.Kind.obstacle() != 0 {
		w.field.add(b)
	}
	if b.dyn != nil {
		w.movable = append(w.movable, b)
	}
	if b.tank != nil {
		w.tanks = append(w.tanks, b)
	}
	if b.turret != nil {
		w.turrets = append(w.turrets, b)
		w.lookout.add(b)
	}
	if b.dyn != nil || b.turret != nil {
		w.actors = append(w.actors, b)
	}
}

func (w *World) leaveCell(b *Body) {
	w.cells[b.cell] = remove(w.cells[b.cell], b)
}

func (w *World) moveTo(b *Body, pos Vec2) {
	if t := b.tank; t != nil {
		if t.weapon != nil && !w.ghost {
			w.movePickup(t.weapon, pos)
		}
		if t.shield != nil {
			w.movePickup(t.shield, pos)
		}
	}
	if b.Kind.obstacle() != 0 {
		before := w.field.area(b)
		b.Pos = pos
		if w.field.area(b) != before {
			w.field.remove(b, before)
			w.field.add(b)
		}
	}
	b.Pos = pos
	if cell := w.cellAt(pos); cell != b.cell {
		w.leaveCell(b)
		b.cell = cell
		w.cells[cell] = append(w.cells[cell], b)
	}
}

func (w *World) cellIndex(x, y int) int {
	x = min(max(x-w.cellLeft, 0), w.cellCols-1)
	y = min(max(y-w.cellTop, 0), w.cellRow-1)
	return y*w.cellCols + x
}

func (w *World) cellAt(p Vec2) int {
	return w.cellIndex(floorInt(p.X/cellSize), floorInt(p.Y/cellSize))
}

// cellsAround returns the cells that may hold bodies touching a body at p.
func (w *World) cellsAround(p Vec2) []int {
	x, y := floorInt(p.X/cellSize-0.5), floorInt(p.Y/cellSize-0.5)
	cells := [4]int{w.cellIndex(x, y), w.cellIndex(x+1, y), w.cellIndex(x, y+1), w.cellIndex(x+1, y+1)}
	slices.Sort(cells[:]) // at the map edge some of them are the same cell
	return slices.Compact(cells[:])
}

// Tick returns the number of steps made since the start of the match.
func (w *World) Tick() uint64 { return w.tick }

// Body returns the body with the given ID, or nil.
func (w *World) Body(id uint32) *Body { return w.bodies[id] }

// FromMap reports whether the ID belongs to an object of the map file.
func (w *World) FromMap(id uint32) bool { return id < w.mapIDs }

// Bounds returns the edges of the map.
func (w *World) Bounds() (left, top, right, bottom float32) {
	return w.left, w.top, w.right, w.bottom
}

// Bodies calls visit for every body in the world.
func (w *World) Bodies(visit func(*Body)) {
	for _, b := range w.bodies {
		visit(b)
	}
}

// BodyCount returns the number of bodies in the world.
func (w *World) BodyCount() int { return len(w.bodies) }

// Movable returns all movable bodies. The slice is valid until the next step.
func (w *World) Movable() []*Body { return w.movable }

// Turrets returns all turrets. The slice is valid until the next step.
func (w *World) Turrets() []*Body { return w.turrets }

// Projectiles returns everything that is flying. The slice is valid until the
// next step.
func (w *World) Projectiles() []*Projectile { return w.projectiles }

// Pickups returns all items by their IDs. The map must not be modified.
func (w *World) Pickups() map[uint32]*Pickup { return w.pickups }

// Players returns all players. The slice must not be modified.
func (w *World) Players() []*Player { return w.players }

// TakeRemoved returns the bodies removed since the previous call.
func (w *World) TakeRemoved() []Removed {
	r := w.removed
	w.removed = nil
	return r
}

// chooseTeam returns team if it has where to appear. Some maps have only team
// spawn points, there the player joins the smallest of the available teams.
func (w *World) chooseTeam(team int) int {
	best, bestSize := team, -1
	for _, s := range w.spawns {
		if s.Team == 0 || s.Team == team {
			return team
		}
		size := 0
		for _, p := range w.players {
			if p.Team == s.Team {
				size++
			}
		}
		if bestSize < 0 || size < bestSize {
			best, bestSize = s.Team, size
		}
	}
	return best
}

// AddPlayer adds a player whose tank appears after a short delay.
func (w *World) AddPlayer(nick, class, skin string, team int) *Player {
	p := &Player{
		ID: w.newID(), Nick: nick, Class: cmp.Or(class, DefaultTankClass), Skin: cmp.Or(skin, "red"),
		Team: w.chooseTeam(min(max(team, 0), MaxTeam)),
	}
	w.players = append(w.players, p)
	w.scheduleRespawn(p)
	return p
}

func (w *World) scheduleRespawn(p *Player) {
	w.after(respawnDelay, func() {
		if !p.left && p.tank == nil {
			w.respawn(p)
		}
	})
}

// RemovePlayer removes a player together with the tank.
func (w *World) RemovePlayer(p *Player) {
	i := slices.Index(w.players, p)
	if i < 0 {
		return
	}
	p.left = true
	w.players = slices.Delete(w.players, i, i+1)
	w.forget(p.Name)
	if p.tank != nil {
		w.remove(p.tank, false, nil)
	}
	w.dropGone()
}

// SetControl sets what the player does from now on.
func (w *World) SetControl(p *Player, c Control) {
	if p.tank != nil && p.bot == nil {
		p.tank.tank.control = c.sanitize()
	}
}

// SetListener sets who reacts to events, normally the scripts of the map.
func (w *World) SetListener(l Listener) { w.listener = l }

// Time returns seconds since the start of the match.
func (w *World) Time() float64 { return w.time }

// Ended reports whether the time or frag limit has been reached.
func (w *World) Ended() bool { return w.time >= w.endedAt }

func (w *World) newID() uint32 {
	id := w.nextID
	w.nextID++
	return id
}

// random returns a number in [0, 65535] from the generator of the original.
func (w *World) random() int {
	w.seed = w.seed*214013 + 2531011
	return int(w.seed >> 16)
}

func (w *World) randomFloat(limit float32) float32 { return float32(w.random()) / 0xffff * limit }

func (w *World) randomVec(length float32) Vec2 {
	return Direction(w.randomFloat(twoPi)).Mul(length)
}

// Step advances the world by one tick.
func (w *World) Step() {
	const dt = Step
	w.tick++
	w.stepping = true
	w.driveBots()

	now := w.time + float64(float32(dt))
	w.runTimers(now)
	w.time = now

	// New actors wait for the next tick.
	for _, a := range slices.Backward(w.actors) {
		if !a.gone() {
			a.step(w, dt)
		}
	}
	w.resolveContacts()
	w.stepping = false
	w.dropGone()
	if w.TimeLimit > 0 && w.time >= float64(w.TimeLimit) {
		w.endedAt = min(w.endedAt, w.time)
	}
}

func (w *World) contains(p Vec2) bool {
	return w.left <= p.X && p.X < w.right && w.top <= p.Y && p.Y < w.bottom
}

func (w *World) respawn(p *Player) {
	s := w.chooseSpawn(p.Team)
	if s == nil {
		w.scheduleRespawn(p) // everything is occupied, try later
		return
	}
	b := newTank(p, w.class(p.Class), s.Pos)
	b.ID = w.newID()
	p.tank = b
	w.add(b)
	shield := w.newPickup(w.newID(), KindShield, s.Pos)
	shield.defaultItem = true
	w.attach(w.addPickup(shield), b)
	if w.names[p.TankName] == nil {
		w.SetName(b, p.TankName)
	}
	b.Dir = s.Dir
	if p.bot != nil {
		p.bot.onRespawn(w)
	}
	w.emit(Event{Type: EventSpawn, ID: b.ID, Ref: p.ID, Pos: b.Pos})
	w.listener.OnRespawn(p)
}

// chooseSpawn picks a random point far from other tanks. If there is none, it
// picks the farthest one.
func (w *World) chooseSpawn(team int) *SpawnPoint {
	const (
		tooClose = 4 * BlockSize * BlockSize
		far      = 400 * BlockSize * BlockSize
	)
	var good []*SpawnPoint
	var best *SpawnPoint
	var bestDist float32
	for _, s := range slices.Backward(w.spawns) {
		if s.dead || s.Team != 0 && s.Team != team {
			continue
		}
		dist := float32(-1) // no tanks at all
		for _, b := range w.tanks {
			if d := b.Pos.Sub(s.Pos).Sqr(); !b.dead && (dist < 0 || d < dist) {
				dist = d
			}
		}
		if dist >= 0 && dist < tooClose {
			continue
		}
		if dist < 0 || dist > far {
			good = append(good, s)
		}
		if best == nil || dist > bestDist {
			best, bestDist = s, dist
		}
	}
	if len(good) > 0 {
		return good[w.random()%len(good)]
	}
	return best
}

// damage hurts a body.
func (w *World) damage(b *Body, d damage) {
	const visibleDamage = 4
	if b.dead || b.destroyed || w.ghost {
		return
	}
	w.listener.OnDamage(b, d.by)
	if b.dead || b.destroyed {
		return
	}
	switch {
	case b.Kind == KindConcrete || b.Kind == KindWater:
		return
	case b.Kind == KindBrick && d.amount >= visibleDamage && b.HealthMax > 0:
		w.emit(Event{Type: EventDamage, Kind: b.Kind, ID: b.ID, Pos: d.hit, Value: d.amount})
	case b.turret != nil && b.turret.state == turretHidden:
		return
	case b.tank != nil && b.tank.shield != nil:
		if t := b.tank; d.amount > 5 || w.time-t.shieldHit > 0.2 {
			w.emit(Event{Type: EventShieldHit, ID: b.ID, Pos: b.Pos, Dir: d.hit.Sub(b.Pos).Norm(), Value: d.amount})
		}
		b.tank.shieldHit = w.time
		d.amount *= 0.2
	}
	if d.amount <= 0 || b.HealthMax <= 0 {
		return
	}
	b.Health -= d.amount
	if b.dyn == nil && b.turret == nil {
		w.touch(b) // walls show how much they are damaged
	}
	if b.Health <= 0 {
		w.destroy(b, d.by)
	}
}

func (w *World) destroy(b *Body, by *Player) {
	if b.dead || b.destroyed {
		return
	}
	b.destroyed = true
	if b.tank != nil || b.turret != nil || b.Kind == KindUserObject {
		w.explode(KindExplosionBig, b.Pos, nil, 0)
	}
	if b.tank != nil {
		p := b.tank.player
		p.Deaths++
		p.tank = nil
		w.scheduleRespawn(p)
		w.listener.OnDie(p)
		w.score(b, by)
	}
	w.listener.OnDestroy(b, by)
	w.remove(b, true, by)
}

// score applies the rules of deathmatch.
func (w *World) score(b *Body, by *Player) {
	victim := b.tank.player
	kill := Event{Type: EventKill, ID: victim.ID}
	shown, at := victim, b.Pos
	delta := 1
	switch {
	case by == nil || by == victim:
		delta = -1
		victim.Score--
		if by != nil {
			kill.Ref = by.ID
		}
	default:
		kill.Ref = by.ID
		kill.Flag = by.Team != 0 && by.Team == victim.Team
		if kill.Flag {
			delta = -1
		}
		by.Score += delta
		shown = by
		if by.tank == nil {
			shown = nil
		} else {
			at = by.tank.Pos
		}
	}
	w.emit(kill)
	if shown != nil {
		w.emit(Event{Type: EventScore, Pos: at, Value: float32(shown.Score), Flag: delta > 0})
	}
	if w.FragLimit > 0 && slices.ContainsFunc(w.players, func(p *Player) bool { return p.Score >= w.FragLimit }) {
		w.endedAt = min(w.endedAt, w.time)
	}
}

// remove takes a body out of the world.
func (w *World) remove(b *Body, destroyed bool, by *Player) {
	if b.dead {
		return
	}
	if t := b.tank; t != nil {
		if p := t.weapon; p != nil {
			p.dropped = true
			w.detach(p)
		}
		if t.shield != nil {
			w.disappear(t.shield)
		}
		if t.player.tank == b {
			t.player.tank = nil
			w.scheduleRespawn(t.player)
		}
	}
	if b.turret != nil {
		w.lookout.remove(b)
	}
	b.dead = true
	w.forget(b.Name)
	w.leaveCell(b)
	if b.Kind.obstacle() != 0 {
		w.field.remove(b, w.field.area(b))
	}
	delete(w.bodies, b.ID)
	delete(w.touched, b.ID)
	r := Removed{ID: b.ID, Kind: b.Kind, Pos: b.Pos, Destroyed: destroyed}
	if by != nil {
		r.By = by.ID
	}
	w.removed = append(w.removed, r)
}

// dropGone forgets dead objects, unless the lists are being iterated.
func (w *World) dropGone() {
	if w.stepping {
		return // Step will do it
	}
	w.actors = slices.DeleteFunc(w.actors, actor.gone)
	w.projectiles = slices.DeleteFunc(w.projectiles, (*Projectile).gone)
	w.triggers = slices.DeleteFunc(w.triggers, (*Trigger).gone)
	w.movable = slices.DeleteFunc(w.movable, (*Body).gone)
	w.tanks = slices.DeleteFunc(w.tanks, (*Body).gone)
	w.turrets = slices.DeleteFunc(w.turrets, (*Body).gone)
	w.spawns = slices.DeleteFunc(w.spawns, func(s *SpawnPoint) bool { return s.dead })
}

// SetName gives an object a name for scripts. An empty name removes it.
// It returns false if the name is taken.
func (w *World) SetName(object any, name string) bool {
	if old, ok := w.names[name]; name != "" && ok && old != object {
		return false
	}
	var field *string
	switch o := object.(type) {
	case *Body:
		field = &o.Name
	case *Pickup:
		field = &o.Name
	case *Trigger:
		field = &o.Name
	case *SpawnPoint:
		field = &o.Name
	case *Player:
		field = &o.Name
	default:
		return false
	}
	w.forget(*field)
	*field = name
	if name != "" {
		w.names[name] = object
	}
	return true
}

func (w *World) forget(name string) {
	if name != "" {
		delete(w.names, name)
	}
}

// Find returns the object with the given name, or nil.
func (w *World) Find(name string) any { return w.names[name] }
