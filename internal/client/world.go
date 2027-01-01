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
	maxLag = 40
	block  = sim.BlockSize
)

type wall struct {
	kind   sim.Kind
	pos    sim.Vec2
	corner int
	damage float32
	look   string
}

type tankView struct {
	last         sim.Vec2
	lastDir      sim.Vec2
	trackL       float32
	trackR       float32
	smoke        float32
	dust         float32
	impacts      []impact
	shotAt       float64
	shotOffset   float32
	shots        int
	shotBy       sim.Kind
	shotBoosted  bool
	barrels      barrels
	minigun      minigun
	motion       motion
	pull         float32
	health       float32
	wear         wear
	engine       *voice
	fire         *voice
	turn         *voice
	boost        *voice
	reload       *voice
	drawn        sim.BodyState
	seen, wasLit bool
}

func newTankView(s sim.BodyState) *tankView {
	return &tankView{last: s.Pos, health: s.Health, shotAt: neverShot, barrels: barrelsAtRest, wear: wear{turn: rnd(4)}}
}

type shot struct {
	pos   sim.Vec2
	dir   sim.Vec2
	left  float32
	kind  sim.Kind
	boost bool
	voice *voice
	live  bool
}

type floatingText struct {
	text string
	kind textKind
	pos  sim.Vec2
	born float64
}

type textKind uint8

const (
	textName textKind = iota
	textGain
	textLoss
)

func (t floatingText) letters(from sprites) (*sprite, tint) {
	modern := from["hud_title"] != nil
	switch {
	case t.kind == textName && modern:
		return from.small(), opaque
	case t.kind == textName:
		return from.title(), opaque
	case t.kind == textGain && modern:
		return from.title(), sound
	case t.kind == textGain:
		return from.get("font_digits_green"), opaque
	case modern:
		return from.title(), dying
	}
	return from.get("font_digits_red"), opaque
}

type message struct {
	text string
	born float64
}

type game struct {
	assets  *assets
	still   bool
	quiet   bool
	watch   func(stroke)
	pool    pool
	drops   []drop
	me      uint32
	welcome *protocol.Welcome
	players map[uint32]protocol.Player
	order   []protocol.Player

	left, top, right, bottom float32

	walls  map[uint32]*wall
	grid   map[[2]int][]uint32
	water  map[[2]int]bool
	wood   map[[2]int]bool
	lamps  []lamp
	items  map[uint32]sim.ItemState
	bodies map[uint32]sim.BodyState
	tanks  map[uint32]*tankView
	nests  map[uint32]*turretView
	shots  map[uint32]*shot
	pred   map[uint32]*shot
	ended  map[uint32]trailEnd
	fired  map[uint32]ownShot

	queue  []*protocol.Snapshot
	shown  *protocol.Snapshot
	latest uint64
	heard  float64
	tick   float64
	time   float64
	delay  displayDelay

	predictor *sim.Predictor
	pending   []protocol.Input
	seq       uint32
	own       sim.BodyState
	alive     bool
	fallen    map[uint32]sim.BodyState
	crates    map[uint32]*crateView
	drift     map[uint32]sim.Vec2
	ping      ping
	slip      sim.Vec2
	swing     float32
	applied   sim.Control
	ownIDs    map[uint32]bool

	effects   effects
	strikes   []strike
	texts     []floatingText
	messages  []message
	banner    message
	camera    sim.Vec2
	ahead     lookout
	shake     float32
	roundEnd  int
	lastRound bool
	over      bool
	ceased    bool
	endedAt   float64
	clock     float64
}

type lamp struct{ pos, dir sim.Vec2 }

type ping struct {
	shown, best uint32
	known       bool
	samples     int
}

func (p *ping) add(ticks uint32) {
	const perSecond = sim.TickRate / 2
	if p.samples == 0 || ticks < p.best {
		p.best = ticks
	}
	if p.samples++; p.samples == perSecond || !p.known {
		p.shown, p.known = p.best, true
	}
	if p.samples == perSecond {
		p.samples = 0
	}
}

func (p *ping) milliseconds() int { return int(p.shown) * 1000 / sim.TickRate }

func (p *ping) reported() uint16 { return uint16(min(p.milliseconds(), math.MaxUint16)) }

type trailEnd struct {
	pos, dir sim.Vec2
	tick     uint64
}

type ownShot struct {
	id   uint32
	last sim.Vec2
	tick uint64
}

func welcomePath(w *protocol.Welcome) string {
	if strings.Contains(w.Map, "/") {
		return w.Map
	}
	return mapPath(w.Map)
}

func (a *assets) hasMap(w *protocol.Welcome) bool {
	file := welcomePath(w)
	return !fs.ValidPath(file) || a.sameMap(file, w.MapHash) != nil
}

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
		bodies: map[uint32]sim.BodyState{}, tanks: map[uint32]*tankView{}, nests: map[uint32]*turretView{}, shots: map[uint32]*shot{},
		pred: map[uint32]*shot{}, ended: map[uint32]trailEnd{}, drift: map[uint32]sim.Vec2{}, fallen: map[uint32]sim.BodyState{}, crates: map[uint32]*crateView{}, fired: map[uint32]ownShot{}, ownIDs: map[uint32]bool{},
		tick: float64(w.Tick), latest: w.Tick, shown: &protocol.Snapshot{Tick: w.Tick},
		delay: displayDelay{ticks: leastDelay},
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
	delete(g.crates, id)
	delete(g.nests, id)
	if v := g.tanks[id]; v != nil {
		v.engine.stop()
		v.fire.stop()
		v.turn.stop()
		v.boost.stop()
		v.reload.stop()
		v.wear.drop()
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

func (g *game) receive(s *protocol.Snapshot) {
	if s.Tick <= g.latest {
		return
	}
	g.latest, g.heard = s.Tick, g.clock
	g.delay.arrived(s.Tick, g.clock)
	if s.InputSeq > 0 && s.InputSeq <= g.seq {
		g.ping.add(g.seq - s.InputSeq)
	}
	g.queue = append(g.queue, s)

	before, crates := g.shotsNow(), g.cratesNow()
	for _, r := range s.Removed {
		g.predictor.Remove(r.ID)
	}
	shownAt, shownDir := g.own.Pos.Add(g.slip), g.own.Dir.Rotate(sim.Direction(g.swing))
	wasAlive := g.alive
	g.alive = false
	var reload float64
	var mine uint32
	for _, b := range s.Bodies {
		g.predictor.Set(b)
		if b.Kind == sim.KindTank && b.PlayerID == g.me {
			g.alive = g.predictor.Own(b.ID)
			reload = b.Reload
			mine = b.ID
			g.ownIDs[b.ID] = true
		}
	}
	if wasAlive && mine != g.own.ID {
		fallen := g.own
		fallen.Pos, fallen.Dir = shownAt, shownDir
		g.fallen[fallen.ID] = fallen
	}
	for len(g.pending) > 0 && g.pending[0].Seq <= s.InputSeq {
		g.applied = g.pending[0].Control
		g.pending = g.pending[1:]
	}
	if !g.alive {
		g.predictor.Own(0)
	}
	for _, e := range s.Events {
		if e.Type == sim.EventLaunch && g.mine(e.Player) {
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
	g.predictor.Sync(s.Tick, shots, g.applied, reload)
	for _, in := range g.pending {
		g.predictor.Step(in.Control)
		g.takePredicted()
	}
	g.predictCrates()
	g.keepCrates(crates)
	defer g.keepShots(before)
	if !g.alive {
		return
	}
	g.own, _ = g.predictor.State()
	const teleport = 64
	g.slip = shownAt.Sub(g.own.Pos)
	g.swing = mixAngle(0, shownDir.Angle()-g.own.Dir.Angle(), 1)
	if !wasAlive || g.slip.Len() > teleport {
		g.slip, g.swing = sim.Vec2{}, 0
	}
}

func (g *game) control(c sim.Control) protocol.Input {
	const maxPending = 120
	if g.over {
		c = sim.Control{}
	}
	g.seq++
	in := protocol.Input{Seq: g.seq, Ping: g.ping.reported(), Control: c}
	g.pending = append(g.pending, in)
	if extra := len(g.pending) - maxPending; extra > 0 {
		g.pending = g.pending[extra:]
	}
	const silence = 0.5
	if g.clock-g.heard < silence && !g.over {
		g.predictor.Step(c)
		g.takePredicted()
		g.predictCrates()
		if g.alive {
			g.own, _ = g.predictor.State()
		}
	}
	const settle, settleShot = 0.85, 0.92
	g.slip, g.swing = g.slip.Mul(settle), g.swing*settle
	for _, v := range g.crates {
		v.settle(settle)
	}
	for id, d := range g.drift {
		g.drift[id] = d.Mul(settleShot)
	}
	return in
}

func (g *game) finish() { g.over = true }

func (g *game) ceaseFire() {
	for id, s := range g.bodies {
		s.Flags &^= sim.FlagFiring
		s.AimSpeed = 0
		g.bodies[id] = s
	}
	g.own.AimSpeed = 0
	g.ceased = true
	for _, shots := range []map[uint32]*shot{g.shots, g.pred} {
		for _, v := range shots {
			v.voice.stop()
			v.voice = nil
		}
	}
}

func (g *game) step() {
	const dt = sim.Step
	g.clock += dt
	target := float64(g.latest) - g.delay.next()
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
		g.tick = min(g.tick, float64(g.shown.Tick))
		if g.over {
			g.ceaseFire()
		}
	}
	g.time = g.tick / sim.TickRate
	g.releaseCrates()

	for id, s := range g.bodies {
		if s.Kind == sim.KindTank {
			g.animateTank(id, g.bodyNow(s), dt)
		} else if s.Kind == sim.KindTurretMinigun {
			g.animateGatling(g.bodyNow(s), dt)
		}
	}
	g.animateShots()
	g.animatePredictedShots()
	g.effects.step(dt)
	g.stepPool()
	g.stepDrops(dt)
	g.shake = max(0, g.shake-dt)

	eye := g.camera
	if g.alive {
		eye = g.own.Pos.Add(g.slip)
	}
	g.camera = g.camera.Add(eye.Sub(g.camera).Mul(0.2))
	g.assets.sounds.listener = g.camera
}

func (g *game) show(s *protocol.Snapshot) {
	for _, b := range s.Bodies {
		g.setBody(b)
	}
	for _, i := range s.Items {
		g.items[i.ID] = i
	}
	for _, e := range s.Events {
		g.noteStrike(e)
		if g.ownShotEvent(e, s.Tick) {
			continue
		}
		g.event(g.whereFell(e, s.Removed))
	}
	g.predictor.ForgetBefore(s.Tick)
	for _, r := range s.Removed {
		g.bodyGone(g.whereBroke(r))
		g.removeBody(r.ID)
		delete(g.items, r.ID)
		delete(g.fallen, r.ID)
	}
	live := map[uint32]bool{}
	for _, p := range s.Projectiles {
		live[p.ID] = true
		if g.mine(p.Owner) {
			continue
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

func (g *game) whereFell(e sim.Event, removed []sim.Removed) sim.Event {
	if e.Type != sim.EventScore && (e.Type != sim.EventExplosion || e.Kind != sim.KindExplosionBig) {
		return e
	}
	for _, r := range removed {
		if fallen, ok := g.fallen[r.ID]; ok && r.Destroyed && r.Pos == e.Pos {
			e.Pos = fallen.Pos
		}
	}
	return e
}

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

func (g *game) bodyNow(s sim.BodyState) sim.BodyState {
	if s.Kind == sim.KindTank && s.PlayerID == g.me && g.alive && g.own.ID == s.ID {
		own := g.own
		own.Pos, own.Dir = own.Pos.Add(g.slip), own.Dir.Rotate(sim.Direction(g.swing))
		own.Health, own.HealthMax, own.Flags, own.Charge = s.Health, s.HealthMax, s.Flags, s.Charge
		if s.Weapon == sim.KindAutoCannon && g.own.Weapon == s.Weapon {
			own.Charge = g.own.Charge
		}
		return own
	}
	if fallen, ok := g.fallen[s.ID]; ok {
		fallen.Health, fallen.HealthMax, fallen.Flags, fallen.Charge = s.Health, s.HealthMax, s.Flags, s.Charge
		return fallen
	}
	s = g.between(s)
	if v := g.crates[s.ID]; v != nil {
		return v.shown(s)
	}
	return s
}

func (g *game) shownAt(id uint32, otherwise sim.Vec2) sim.Vec2 {
	if s, ok := g.bodies[id]; ok {
		return g.bodyNow(s).Pos
	}
	return otherwise
}

func (g *game) ownNow() sim.BodyState { return g.bodyNow(g.bodies[g.own.ID]) }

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
			if !found {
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

func (g *game) mine(owner uint32) bool { return owner != 0 && owner == g.me }

func (g *game) ownShotEvent(e sim.Event, tick uint64) bool {
	switch e.Type {
	case sim.EventShoot, sim.EventReload:
		return g.ownIDs[e.ID] && g.predictor.Reported(e, tick)
	case sim.EventLaunch:
		return g.mine(e.Player)
	}
	return false
}

func (g *game) takePredicted() {
	for _, e := range g.predictor.TakeEvents() {
		g.event(e)
	}
	for _, s := range g.predictor.TakeEnded() {
		_, done := g.ended[s.ID]
		if g.pred[s.ID] != nil || !done {
			g.trailOwn(g.shifted(s))
		}
		g.ended[s.ID] = trailEnd{pos: s.Pos, dir: s.Velocity.Norm(), tick: g.latest}
	}
}

func (g *game) shifted(s sim.ShotState) sim.ShotState {
	const near, far = 128, 256
	k := max(0, min(1, (far-s.Pos.Sub(g.own.Pos).Len())/(far-near)))
	s.Pos = s.Pos.Add(g.slip.Mul(k))
	s.Start = s.Start.Add(g.slip.Mul(k))
	s.Pos = s.Pos.Add(g.drift[s.ID])
	return s
}

func (g *game) shotsNow() map[uint32]sim.Vec2 {
	at := map[uint32]sim.Vec2{}
	for _, s := range g.predictedShots() {
		at[s.ID] = s.Pos
	}
	return at
}

func (g *game) keepShots(shown map[uint32]sim.Vec2) {
	g.drift = nil
	const tooFar = 5 * block
	drift := map[uint32]sim.Vec2{}
	for id, at := range g.shotsNow() {
		if was, ok := shown[id]; ok && was.Sub(at).Len() < tooFar {
			drift[id] = was.Sub(at)
		}
	}
	g.drift = drift
}

func (g *game) predictedShots() []sim.ShotState {
	if g.predictor == nil {
		return nil
	}
	shots := g.predictor.Shots()
	for i, s := range shots {
		shots[i] = g.shifted(s)
	}
	return shots
}

func (g *game) eachProjectile(visit func(p protocol.Projectile)) {
	g.flying(visit)
	for _, s := range g.predictedShots() {
		visit(protocol.Projectile{
			ID: s.ID, Owner: g.me, Serial: s.Serial, Kind: s.Kind, Boosted: s.Boosted,
			Pos: s.Pos, Velocity: s.Velocity,
		})
	}
}
