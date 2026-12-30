package client

import (
	"errors"
	"io/fs"
	"math"
	"strings"

	"tzod/internal/mapfile"
	"tzod/internal/protocol"
	"tzod/internal/sim"
)

const (
	// renderDelay is how far the picture is behind the last snapshot, in ticks.
	// Moving objects are drawn between two known states.
	renderDelay = 4
	maxLag      = 40 // ticks, a larger lag is skipped at once
	block       = sim.BlockSize
)

type wall struct {
	kind   sim.Kind
	pos    sim.Vec2
	corner int
	damage float32 // from 0 to 1
	look   string  // of a user object
}

// tankView is what the picture needs to know about a tank besides its state.
type tankView struct {
	last         sim.Vec2 // position on the previous tick
	lastDir      sim.Vec2
	trackL       float32 // way until the next track mark
	trackR       float32
	smoke        float32
	shotAt       float64 // seconds
	shotOffset   float32 // across the gun
	shots        int
	health       float32
	engine       *voice
	fire         *voice
	turn         *voice
	boost        *voice
	drawn        sim.BodyState
	seen, wasLit bool
}

type shot struct {
	pos   sim.Vec2 // the end of its trail
	dir   sim.Vec2
	left  float32 // way until the next trail particle
	kind  sim.Kind
	boost bool
	voice *voice
	live  bool
}

type floatingText struct {
	text string
	font string
	pos  sim.Vec2
	born float64
}

type message struct {
	text string
	born float64
}

// game is one round as the client sees it.
type game struct {
	assets  *assets
	still   bool   // a picture for the editor: no camera limits and labels
	me      uint32 // player ID
	welcome *protocol.Welcome
	players map[uint32]protocol.Player
	order   []protocol.Player

	left, top, right, bottom float32

	walls  map[uint32]*wall
	grid   map[[2]int][]uint32 // walls by blocks
	water  map[[2]int]bool
	wood   map[[2]int]bool
	lamps  []lamp
	items  map[uint32]sim.ItemState
	bodies map[uint32]sim.BodyState // tanks, turrets and crates now
	tanks  map[uint32]*tankView
	shots  map[uint32]*shot
	pred   map[uint32]*shot    // own shots predicted on this computer
	ended  map[uint32]trailEnd // own shots with a finished trail
	fired  map[uint32]ownShot  // own shots by the ID that the server gave them

	queue  []*protocol.Snapshot // not shown yet
	shown  *protocol.Snapshot
	latest uint64
	heard  float64 // clock at the last snapshot
	tick   float64 // what is on the screen
	time   float64 // the same in seconds

	predictor *sim.Predictor
	pending   []protocol.Input // not confirmed by the server
	seq       uint32
	own       sim.BodyState
	alive     bool
	slip      sim.Vec2        // correction that has not been shown yet
	attack    bool            // last attack that the server has applied
	ownIDs    map[uint32]bool // our tanks in this round, for delayed events

	effects  effects
	texts    []floatingText
	messages []message
	banner   message // from the scenario
	camera   sim.Vec2
	shake    float32
	roundEnd int // seconds to the next round, 0 while playing
	endedAt  float64
	clock    float64 // seconds on this computer
}

type lamp struct{ pos, dir sim.Vec2 }

type trailEnd struct {
	pos, dir sim.Vec2
	tick     uint64
}

type ownShot struct {
	id   uint32
	last sim.Vec2
	tick uint64
}

// welcomePath returns where the map of the round may be on this computer.
func welcomePath(w *protocol.Welcome) string {
	if strings.Contains(w.Map, "/") {
		return w.Map // scenarios keep maps in their own directories
	}
	return mapPath(w.Map)
}

// hasMap reports whether the round can be started without asking for its map.
func (a *assets) hasMap(w *protocol.Welcome) bool {
	file := welcomePath(w)
	return !fs.ValidPath(file) || a.sameMap(file, w.MapHash) != nil // newGame tells about the bad name
}

// newGame prepares the round described by the server.
func newGame(a *assets, w *protocol.Welcome, clock float64) (*game, error) {
	file := welcomePath(w)
	if !fs.ValidPath(file) {
		return nil, errors.New(a.trf("bad map name %q", w.Map))
	}
	data := a.sameMap(file, w.MapHash)
	if data == nil {
		return nil, errors.New(a.trf("no map %q", w.Map))
	}
	m, err := mapfile.Parse(data)
	if err != nil {
		return nil, err
	}
	predictor, err := sim.NewPredictor(m)
	if err != nil {
		return nil, err
	}
	world, err := sim.NewWorld(m, 0)
	if err != nil {
		return nil, err
	}
	if w.TickRate != sim.TickRate {
		return nil, errors.New("the server runs at another speed")
	}

	g := &game{
		assets: a, me: w.PlayerID, welcome: w, predictor: predictor, clock: clock,
		players: map[uint32]protocol.Player{}, walls: map[uint32]*wall{}, grid: map[[2]int][]uint32{},
		water: map[[2]int]bool{}, wood: map[[2]int]bool{}, items: map[uint32]sim.ItemState{},
		bodies: map[uint32]sim.BodyState{}, tanks: map[uint32]*tankView{}, shots: map[uint32]*shot{},
		pred: map[uint32]*shot{}, ended: map[uint32]trailEnd{}, fired: map[uint32]ownShot{}, ownIDs: map[uint32]bool{},
		tick: float64(w.Tick), latest: w.Tick, shown: &protocol.Snapshot{Tick: w.Tick},
	}
	g.left, g.top, g.right, g.bottom = world.Bounds()
	g.camera = sim.Vec2{X: (g.left + g.right) / 2, Y: (g.top + g.bottom) / 2}

	world.Bodies(func(b *sim.Body) {
		if s := b.State(); s.Kind != sim.KindCrate && !s.Kind.IsTurret() {
			g.setWall(s, b.Texture)
		}
	})
	for _, o := range m.Objects {
		pos := sim.Vec2{X: o.Float("x", 0), Y: o.Float("y", 0)}
		switch o.Class() {
		case "wood":
			g.wood[blockAt(pos)] = true
		case "spotlight":
			if o.Int("active", 1) != 0 {
				g.lamps = append(g.lamps, lamp{pos, sim.Direction(o.Float("dir", 0))})
			}
		}
	}
	if err := errors.Join(checkTick(w.Tick), g.checkBodies(w.Bodies), g.checkItems(w.Items)); err != nil {
		return nil, err
	}
	for _, id := range w.Removed {
		g.removeBody(id)
		predictor.Remove(id)
	}
	for _, s := range w.Bodies {
		g.setBody(s)
		predictor.Set(s)
	}
	for _, i := range w.Items {
		g.items[i.ID] = i
	}
	return g, nil
}

func blockAt(p sim.Vec2) [2]int {
	return [2]int{int(math.Floor(float64(p.X / block))), int(math.Floor(float64(p.Y / block)))}
}

func isStatic(k sim.Kind) bool {
	switch k {
	case sim.KindBrick, sim.KindConcrete, sim.KindWater, sim.KindUserObject:
		return true
	}
	return false
}

func (g *game) setWall(s sim.BodyState, look string) {
	at := blockAt(s.Pos)
	w := g.walls[s.ID]
	if w != nil && blockAt(w.pos) != at {
		look = w.look
		g.removeBody(s.ID)
		w = nil
	}
	if w == nil {
		w = &wall{look: look}
		g.walls[s.ID] = w
		g.grid[at] = append(g.grid[at], s.ID)
	}
	w.kind, w.pos, w.corner = s.Kind, s.Pos, int(s.Corner)%5
	if s.HealthMax > 0 {
		w.damage = max(0, min(1, 1-s.Health/s.HealthMax))
	}
	if s.Kind == sim.KindWater {
		g.water[at] = true
	}
}

func (g *game) setBody(s sim.BodyState) {
	if isStatic(s.Kind) {
		g.setWall(s, "")
		return
	}
	g.bodies[s.ID] = s
}

func (g *game) removeBody(id uint32) {
	if w := g.walls[id]; w != nil {
		at := blockAt(w.pos)
		list := g.grid[at][:0]
		for _, other := range g.grid[at] {
			if other != id {
				list = append(list, other)
			}
		}
		g.grid[at] = list
		if w.kind == sim.KindWater {
			delete(g.water, at)
		}
		delete(g.walls, id)
	}
	delete(g.bodies, id)
	if v := g.tanks[id]; v != nil {
		v.engine.stop()
		v.fire.stop()
		v.turn.stop()
		v.boost.stop()
		delete(g.tanks, id)
	}
}

func (g *game) setPlayers(list []protocol.Player) {
	old := g.players
	g.players, g.order = map[uint32]protocol.Player{}, list
	for _, p := range list {
		if _, known := old[p.ID]; !known && len(old) > 0 {
			g.say(g.assets.trf("%s joined the game", p.Nick))
		}
		g.players[p.ID] = p
		g.predictor.SetClass(p.ID, p.Class)
	}
	for id, p := range old {
		if _, stays := g.players[id]; !stays {
			g.say(g.assets.trf("%s left the game", p.Nick))
		}
	}
}

func (g *game) say(text string) {
	const maxLines = 6
	g.messages = append(g.messages, message{text, g.clock})
	if extra := len(g.messages) - maxLines; extra > 0 {
		g.messages = g.messages[extra:]
	}
}

// receive takes a new snapshot: it corrects the prediction at once and leaves
// the rest for the time when it is shown.
func (g *game) receive(s *protocol.Snapshot) {
	if s.Tick <= g.latest {
		return
	}
	g.latest, g.heard = s.Tick, g.clock
	g.queue = append(g.queue, s)

	for _, r := range s.Removed {
		g.predictor.Remove(r.ID)
	}
	shownAt := g.own.Pos.Add(g.slip)
	wasAlive := g.alive
	g.alive = false
	var reload float32
	for _, b := range s.Bodies {
		g.predictor.Set(b)
		if b.Kind == sim.KindTank && b.PlayerID == g.me {
			g.alive = g.predictor.Own(b.ID)
			reload = b.Reload
			g.ownIDs[b.ID] = true
		}
	}
	for len(g.pending) > 0 && g.pending[0].Seq <= s.InputSeq {
		g.attack = g.pending[0].Control.Attack
		g.pending = g.pending[1:]
	}
	if !g.alive {
		g.predictor.Own(0) // the shots of the dead tank fly on
	}
	for _, e := range s.Events {
		if e.Type == sim.EventLaunch && g.mine(e.Ref) {
			g.fired[e.ID] = ownShot{id: sim.ShotID(e.Serial), last: e.Pos, tick: s.Tick}
		}
	}
	var shots []sim.ShotState
	for _, p := range s.Projectiles {
		if g.mine(p.Owner) {
			start := p.Pos
			if f, ok := g.fired[p.ID]; ok && f.tick == s.Tick {
				start = f.last
			}
			shots = append(shots, sim.ShotState{
				ID: p.ID, Serial: p.Serial, Kind: p.Kind, Boosted: p.Boosted,
				Pos: p.Pos, Start: start, Velocity: p.Velocity, KindState: p.KindState,
			})
		}
	}
	g.predictor.Sync(s.Tick, shots, g.attack, reload)
	for _, in := range g.pending {
		g.predictor.Step(in.Control)
		g.takePredicted()
	}
	if !g.alive {
		return
	}
	g.own, _ = g.predictor.State()
	const teleport = 64
	g.slip = shownAt.Sub(g.own.Pos)
	if !wasAlive || g.slip.Len() > teleport {
		g.slip = sim.Vec2{}
	}
}

// control applies the input of the player and returns it for the server.
func (g *game) control(c sim.Control) protocol.Input {
	const maxPending = 120
	g.seq++
	in := protocol.Input{Seq: g.seq, Control: c}
	g.pending = append(g.pending, in)
	if extra := len(g.pending) - maxPending; extra > 0 {
		g.pending = g.pending[extra:]
	}
	const silence = 0.5 // the world is frozen or the connection is lost
	if g.clock-g.heard < silence {
		g.predictor.Step(c)
		g.takePredicted()
		if g.alive {
			g.own, _ = g.predictor.State()
		}
	}
	g.slip = g.slip.Mul(0.85)
	return in
}

// step moves the picture by one tick.
func (g *game) step() {
	const dt = sim.Step
	g.clock += dt
	target := float64(g.latest) - renderDelay
	if d := target - g.tick; math.Abs(d) > maxLag {
		g.tick = target
	} else {
		g.tick += 1 + max(-0.25, min(0.25, d*0.05))
	}
	for len(g.queue) > 0 && float64(g.queue[0].Tick) <= g.tick {
		g.show(g.queue[0])
		g.queue = g.queue[1:]
	}
	if len(g.queue) == 0 {
		g.tick = min(g.tick, float64(g.shown.Tick)) // nothing is known about the future
	}
	g.time = g.tick / sim.TickRate

	for id, s := range g.bodies {
		if s.Kind == sim.KindTank {
			g.animateTank(id, g.bodyNow(s), dt)
		}
	}
	g.animateShots()
	g.animatePredictedShots()
	g.effects.step(dt)
	g.shake = max(0, g.shake-dt)

	eye := g.camera
	if g.alive {
		eye = g.own.Pos.Add(g.slip)
	}
	g.camera = g.camera.Add(eye.Sub(g.camera).Mul(0.2))
	g.assets.sounds.listener = g.camera
}

// show applies a snapshot to the picture.
func (g *game) show(s *protocol.Snapshot) {
	for _, b := range s.Bodies {
		g.setBody(b)
	}
	for _, i := range s.Items {
		g.items[i.ID] = i
	}
	for _, e := range s.Events {
		if g.ownShotEvent(e) {
			continue
		}
		g.event(e)
	}
	for _, r := range s.Removed {
		g.bodyGone(r)
		g.removeBody(r.ID)
		delete(g.items, r.ID)
	}
	live := map[uint32]bool{}
	for _, p := range s.Projectiles {
		live[p.ID] = true
		if g.mine(p.Owner) {
			continue // it is predicted
		}
		if g.shots[p.ID] == nil {
			g.shots[p.ID] = &shot{pos: p.Pos, kind: p.Kind, boost: p.Boosted}
		}
		g.shots[p.ID].live = true
	}
	for id, v := range g.shots {
		if !live[id] {
			v.voice.stop()
			delete(g.shots, id)
		}
	}
	g.shown = s
}

// next returns the snapshot after the shown one and the position between them.
func (g *game) next() (*protocol.Snapshot, float32) {
	if len(g.queue) == 0 {
		return nil, 0
	}
	n := g.queue[0]
	return n, max(0, min(1, float32((g.tick-float64(g.shown.Tick))/float64(n.Tick-g.shown.Tick))))
}

func mix(a, b sim.Vec2, k float32) sim.Vec2 { return a.Add(b.Sub(a).Mul(k)) }

func mixAngle(a, b, k float32) float32 {
	d := float32(math.Remainder(float64(b-a), 2*math.Pi))
	return a + d*k
}

// bodyNow returns the state of a body between two snapshots. The own tank is
// drawn where it is predicted to be.
func (g *game) bodyNow(s sim.BodyState) sim.BodyState {
	if s.Kind == sim.KindTank && s.PlayerID == g.me && g.alive && g.own.ID == s.ID {
		own := g.own
		own.Pos = own.Pos.Add(g.slip)
		own.Health, own.HealthMax, own.Flags, own.Charge = s.Health, s.HealthMax, s.Flags, s.Charge
		return own
	}
	n, k := g.next()
	if n == nil {
		return s
	}
	for i := range n.Bodies {
		if b := &n.Bodies[i]; b.ID == s.ID {
			s.Pos = mix(s.Pos, b.Pos, k)
			if dir := mix(s.Dir, b.Dir, k).Norm(); dir != (sim.Vec2{}) {
				s.Dir = dir
			}
			s.Aim = mixAngle(s.Aim, b.Aim, k)
			s.Charge += (b.Charge - s.Charge) * k
			break
		}
	}
	return s
}

// ownNow returns the state of the own tank with everything the server knows
// about it. The predictor does not know the heat of the gun, for example.
func (g *game) ownNow() sim.BodyState { return g.bodyNow(g.bodies[g.own.ID]) }

// flying returns projectiles where they are now.
func (g *game) flying(visit func(p protocol.Projectile)) {
	n, k := g.next()
	for _, p := range g.shown.Projectiles {
		if g.mine(p.Owner) {
			continue
		}
		found := false
		if n != nil {
			for i := range n.Projectiles {
				if n.Projectiles[i].ID == p.ID {
					p.Pos = mix(p.Pos, n.Projectiles[i].Pos, k)
					found = true
					break
				}
			}
			if !found { // it hits something on the way
				way := p.Velocity.Mul(k * float32(n.Tick-g.shown.Tick) * sim.Step)
				for i := range n.Events {
					if e := &n.Events[i]; e.Type == sim.EventHit && e.ID == p.ID {
						if limit := e.Pos.Sub(p.Pos); limit.Sqr() < way.Sqr() {
							way = limit
						}
						break
					}
				}
				p.Pos = p.Pos.Add(way)
			}
		}
		visit(p)
	}
}

// mine reports whether a projectile with this owner has been fired by the player.
// Turrets have no owner, and a spectator has no ID.
func (g *game) mine(owner uint32) bool { return owner != 0 && owner == g.me }

// ownShotEvent reports whether an event of the server describes a shot that
// this computer predicts itself.
func (g *game) ownShotEvent(e sim.Event) bool {
	switch e.Type {
	case sim.EventShoot:
		return g.ownIDs[e.ID] && g.predictor.Reported(e)
	case sim.EventLaunch:
		return g.mine(e.Ref)
	}
	return false
}

// takePredicted shows the firing events that the prediction has just made.
func (g *game) takePredicted() {
	for _, e := range g.predictor.TakeEvents() {
		g.event(e)
	}
	for _, s := range g.predictor.TakeEnded() {
		_, done := g.ended[s.ID]
		if g.pred[s.ID] != nil || !done { // every correction ends the same shot again
			g.trailOwn(g.shifted(s))
		}
		g.ended[s.ID] = trailEnd{pos: s.Pos, dir: s.Velocity.Norm(), tick: g.latest}
	}
}

// shifted moves an own shot together with the tank by the correction that has
// not been shown yet. The further the shot is, the less it has to do with the
// tank.
func (g *game) shifted(s sim.ShotState) sim.ShotState {
	const near, far = 128, 256
	k := max(0, min(1, (far-s.Pos.Sub(g.own.Pos).Len())/(far-near)))
	s.Pos = s.Pos.Add(g.slip.Mul(k))
	s.Start = s.Start.Add(g.slip.Mul(k))
	return s
}

// predictedShots returns the own projectiles at the predicted moment.
func (g *game) predictedShots() []sim.ShotState {
	if g.predictor == nil { // the editor draws a world without a game
		return nil
	}
	shots := g.predictor.Shots()
	for i, s := range shots {
		shots[i] = g.shifted(s)
	}
	return shots
}

// eachProjectile visits every projectile that is drawn now: those of other
// tanks from the snapshots, and the own ones from the prediction.
func (g *game) eachProjectile(visit func(p protocol.Projectile)) {
	g.flying(visit)
	for _, s := range g.predictedShots() {
		visit(protocol.Projectile{
			ID: s.ID, Owner: g.me, Serial: s.Serial, Kind: s.Kind, Boosted: s.Boosted,
			Pos: s.Pos, Velocity: s.Velocity,
		})
	}
}
