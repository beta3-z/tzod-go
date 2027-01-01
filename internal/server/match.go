package server

import (
	"cmp"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"math"
	"runtime/debug"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"tzod/internal/mapfile"
	"tzod/internal/protocol"
	"tzod/internal/sim"
)

const (
	snapshotEvery = 2
	maxCatchUp    = 6
	sendQueue     = 128
	pingsEvery    = sim.TickRate
	mostPing      = 999
	stalledAfter  = 5 * time.Second
	scoreKept     = 30 * time.Second
)

var (
	errFull    = errors.New("the server is full")
	errEnded   = errors.New("the match is over")
	errStalled = errors.New("the game does not answer")
)

type MapFile struct {
	Name  string
	Data  []byte
	Ready *ReadyMap
}

type ReadyMap struct {
	Parsed *mapfile.Map
	Packed []byte
	Hash   [32]byte
}

type Scripts interface {
	Step()
	TakeMessages() []string
	Close()
}

type Scenario interface {
	Scripts
	World() *sim.World
	Map() (name string, data []byte)
	Night() bool
	Frozen() bool
	Stopped() bool
}

type Config struct {
	Maps          []MapFile
	StartScenario func() (Scenario, error)
	MaxPlayers    int
	Password      string
	NoHeavy       bool
	IdleLimit     time.Duration
	Bots          int
	Difficulty    sim.Difficulty
	Roster        []Bot
	Fill          int
	OneRound      bool
	FragLimit     int
	TimeLimit     time.Duration
	Night         bool
	Seed          uint32
	Break         time.Duration
	StartScripts  func(w *sim.World, m *mapfile.Map) (Scripts, error)
	Log           *slog.Logger
}

type Bot struct {
	Nick, Class, Skin string
	Team              int
	Difficulty        sim.Difficulty
}

func UsualBots(n int, d sim.Difficulty) []Bot {
	list := make([]Bot, n)
	for i := range list {
		list[i] = Bot{Nick: botNames[i%len(botNames)], Class: sim.DefaultTankClass, Skin: botSkins[i%len(botSkins)], Difficulty: d}
	}
	return list
}

type score struct {
	score, deaths int
	left          time.Time
}

type client struct {
	hello protocol.Hello
	out   chan []byte
	quit  chan struct{}

	mu     sync.Mutex
	inputs InputQueue
	chat   []string
	talk   bucket
	asked  [32]byte
	deeds  sim.Control
	active bool
	why    string

	mayTakeMap func() bool

	player   *sim.Player
	applied  protocol.Input
	mapSent  bool
	idle     int
	finished bool
}

func newClient(hello protocol.Hello) *client {
	hello.Nick, hello.Skin = protocol.CleanNick(hello.Nick), protocol.CleanText(hello.Skin, protocol.MaxNick)
	return &client{hello: hello, out: make(chan []byte, sendQueue), quit: make(chan struct{}), talk: bucket{rate: chatRate, burst: chatBurst}}
}

func (c *client) addInput(in protocol.Input) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.inputs.Add(in)
	deeds := in.Control
	deeds.WeaponAngle, deeds.RotateWeapon = 0, false
	if deeds != c.deeds {
		c.deeds, c.active = deeds, true
	}
}

func (c *client) nextInput() protocol.Input {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.applied = c.inputs.Next()
	c.idle++
	if c.active {
		c.idle, c.active = 0, false
	}
	return c.applied
}

func (c *client) dropControls() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.inputs.DropControls()
}

func (c *client) addChat(text string) {
	const maxWaiting = 3
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.chat) < maxWaiting && c.talk.allow(time.Now()) {
		c.chat = append(c.chat, text)
		c.active = true
	}
}

func (c *client) takeChat() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	chat := c.chat
	c.chat = nil
	return chat
}

func (c *client) askMap(hash [32]byte) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.asked = hash
}

func (c *client) takeAsked() [32]byte {
	c.mu.Lock()
	defer c.mu.Unlock()
	hash := c.asked
	c.asked = [32]byte{}
	return hash
}

type Match struct {
	scores map[[16]byte]score

	cfg    Config
	key    protocol.Key
	hashes [][32]byte
	mapNow int
	paused atomic.Bool
	beat   atomic.Int64

	clients []*client
	joins   chan joinRequest
	ended   chan struct{}

	round     int
	world     *sim.World
	scripts   Scripts
	scenario  Scenario
	breakLeft int
	over      bool

	goneForever  []uint32
	lastBodies   map[uint32]sim.BodyState
	lastItems    map[uint32]sim.ItemState
	extraBodies  map[uint32]struct{}
	removed      []sim.Removed
	events       []sim.Event
	playersDirty bool
	sentPings    map[uint32]uint16

	packed     []byte
	packedHash [32]byte
}

type joinRequest struct {
	client *client
	result chan error
}

func NewMatch(cfg Config) (*Match, error) {
	if len(cfg.Maps) == 0 && cfg.StartScenario == nil {
		return nil, errors.New("no maps to play")
	}
	cfg.Break = cmp.Or(cfg.Break, 8*time.Second)
	if cfg.Roster == nil {
		cfg.Roster = UsualBots(cfg.Bots, cfg.Difficulty)
	}
	if cfg.Log == nil {
		cfg.Log = slog.New(slog.DiscardHandler)
	}
	key, err := protocol.NewKey(cfg.Password)
	if err != nil {
		return nil, err
	}
	m := &Match{cfg: cfg, key: key, joins: make(chan joinRequest), ended: make(chan struct{})}
	for _, f := range cfg.Maps {
		if f.Ready != nil {
			m.hashes = append(m.hashes, f.Ready.Hash)
			continue
		}
		if _, _, err := newWorld(f, 0); err != nil {
			return nil, err
		}
		m.hashes = append(m.hashes, sha256.Sum256(f.Data))
	}
	if err := m.startRound(); err != nil {
		return nil, err
	}
	return m, nil
}

func (f MapFile) parse() (*mapfile.Map, error) {
	if f.Ready != nil {
		return f.Ready.Parsed, nil
	}
	return mapfile.Parse(f.Data)
}

func newWorld(f MapFile, seed uint32) (*sim.World, *mapfile.Map, error) {
	data, err := f.parse()
	if err != nil {
		return nil, nil, fmt.Errorf("map %q: %w", f.Name, err)
	}
	w, err := sim.NewWorld(data, seed)
	if err != nil {
		return nil, nil, fmt.Errorf("map %q: %w", f.Name, err)
	}
	return w, data, nil
}

var botNames = [...]string{"Insert", "Sulik", "Frank", "Zorg", "Mimo", "Dexter", "Hornet", "Rusty", "Bolt", "Viper", "Smokey", "Titan"}

var botSkins = [...]string{"red", "yellow", "blue", "neutral"}

func (m *Match) startRound() error {
	if m.scripts != nil {
		m.scripts.Close()
		m.scripts, m.scenario = nil, nil
	}
	if m.cfg.StartScenario != nil {
		scenario, err := m.cfg.StartScenario()
		if err != nil {
			return err
		}
		m.scripts, m.scenario = scenario, scenario
		m.enter(scenario.World())
		return nil
	}

	m.mapNow = m.round % len(m.cfg.Maps)
	w, data, err := newWorld(m.cfg.Maps[m.mapNow], m.cfg.Seed+uint32(m.round))
	if err != nil {
		return err
	}
	w.FragLimit, w.TimeLimit = m.cfg.FragLimit, float32(m.cfg.TimeLimit.Seconds())
	for _, b := range m.cfg.Roster {
		w.AddBot(b.Nick, b.Class, b.Skin, b.Team, b.Difficulty)
	}
	m.balanceBots(w)
	if m.cfg.StartScripts != nil {
		if m.scripts, err = m.cfg.StartScripts(w, data); err != nil {
			m.cfg.Log.Warn("scripts failed", "map", m.cfg.Maps[m.mapNow].Name, "err", err)
		}
	}
	m.enter(w)
	return nil
}

func (m *Match) balanceBots(w *sim.World) {
	if m.cfg.Fill == 0 {
		return
	}
	var bots []*sim.Player
	for _, p := range w.Players() {
		if p.IsBot() {
			bots = append(bots, p)
		}
	}
	want := max(0, m.cfg.Fill-len(m.clients))
	for ; len(bots) > want; m.playersDirty = true {
		worst := 0
		for i, p := range bots {
			if p.Score < bots[worst].Score {
				worst = i
			}
		}
		w.RemovePlayer(bots[worst])
		bots = slices.Delete(bots, worst, worst+1)
	}
	for _, b := range UsualBots(m.cfg.Fill, m.cfg.Difficulty) {
		if len(bots) >= want {
			return
		}
		if !slices.ContainsFunc(bots, func(p *sim.Player) bool { return p.Nick == b.Nick }) {
			bots = append(bots, w.AddBot(b.Nick, b.Class, b.Skin, b.Team, b.Difficulty))
			m.playersDirty = true
		}
	}
}

func (m *Match) enter(w *sim.World) {
	m.world, m.breakLeft = w, 0
	m.scores = map[[16]byte]score{}
	m.goneForever, m.removed, m.events = nil, nil, nil
	m.lastBodies, m.lastItems = map[uint32]sim.BodyState{}, map[uint32]sim.ItemState{}
	m.extraBodies = map[uint32]struct{}{}
	for _, c := range m.clients {
		c.player, c.mapSent = nil, false
		c.dropControls()
	}
	for _, c := range m.clients {
		m.addPlayer(c)
	}
	m.collect()
	for _, b := range w.TakeTouched() {
		m.extraBodies[b.ID] = struct{}{}
	}
	for _, c := range m.clients {
		m.sendWelcome(c)
	}
	m.playersDirty = true
}

func (m *Match) classFor(c *client) string {
	class := c.hello.Class
	if !m.world.HasClass(class) || m.cfg.NoHeavy && class == sim.HeavyTankClass {
		return sim.DefaultTankClass
	}
	return class
}

func (m *Match) addPlayer(c *client) {
	if m.scenario == nil {
		c.player = m.world.AddPlayer(c.hello.Nick, m.classFor(c), c.hello.Skin, int(c.hello.Team))
		m.returnScore(c)
		return
	}
	var sample *sim.Player
	for _, p := range m.world.Players() {
		if !p.Local {
			continue
		}
		sample = p
		if !slices.ContainsFunc(m.clients, func(c *client) bool { return c.player == p }) {
			p.Nick = c.hello.Nick
			c.player = p
			return
		}
	}
	if sample != nil {
		c.player = m.world.AddPlayer(c.hello.Nick, sample.Class, c.hello.Skin, sample.Team)
		c.player.OnDie, c.player.OnRespawn = sample.OnDie, sample.OnRespawn
	}
}

func (m *Match) keepScore(c *client) {
	if c.hello.Token == ([16]byte{}) {
		return
	}
	now := time.Now()
	maps.DeleteFunc(m.scores, func(_ [16]byte, s score) bool { return now.Sub(s.left) >= scoreKept })
	m.scores[c.hello.Token] = score{c.player.Score, c.player.Deaths, now}
}

func (m *Match) returnScore(c *client) {
	for _, old := range m.clients {
		if old != c && old.player != nil && old.hello.Token == c.hello.Token && c.hello.Token != ([16]byte{}) {
			m.keepScore(old)
			old.hello.Token = [16]byte{}
		}
	}
	if s, ok := m.scores[c.hello.Token]; ok && time.Since(s.left) < scoreKept {
		c.player.Score, c.player.Deaths = s.score, s.deaths
	}
	delete(m.scores, c.hello.Token)
}

func (m *Match) SetPaused(paused bool) { m.paused.Store(paused) }

func (m *Match) Alive() bool {
	select {
	case <-m.ended:
		return false
	default:
		return time.Since(time.Unix(0, m.beat.Load())) < stalledAfter
	}
}

func (m *Match) Run(ctx context.Context) (err error) {
	defer func() {
		if reason := recover(); reason != nil {
			err = fmt.Errorf("the match failed: %v", reason)
			m.cfg.Log.Error("the match failed", "err", reason, "stack", string(debug.Stack()))
		}
		if failure := m.close(); err == nil {
			err = failure
		}
	}()
	m.loop(ctx)
	return nil
}

func (m *Match) close() (err error) {
	defer func() {
		if reason := recover(); reason != nil {
			err = fmt.Errorf("the scripts failed to close: %v", reason)
			m.cfg.Log.Error("the scripts failed to close", "err", reason, "stack", string(debug.Stack()))
		}
	}()
	close(m.ended)
	for _, c := range m.clients {
		c.finish()
	}
	if m.scripts != nil {
		m.scripts.Close()
	}
	return nil
}

func (m *Match) loop(ctx context.Context) {
	const tick = time.Second / sim.TickRate
	ticker := time.NewTicker(tick)
	defer ticker.Stop()
	next := time.Now().Add(tick)
	m.beat.Store(time.Now().UnixNano())
	for {
		select {
		case <-ctx.Done():
			return
		case r := <-m.joins:
			r.result <- m.addClient(r.client)
		case <-ticker.C:
			m.beat.Store(time.Now().UnixNano())
			for range maxCatchUp {
				if time.Until(next) > 0 {
					break
				}
				if m.step(); m.over {
					return
				}
				next = next.Add(tick)
			}
			if time.Since(next) > 0 {
				next = time.Now().Add(tick)
			}
		}
	}
}

func (m *Match) join(ctx context.Context, c *client) error {
	r := joinRequest{client: c, result: make(chan error, 1)}
	select {
	case m.joins <- r:
	case <-m.ended:
		return errEnded
	case <-ctx.Done():
		return ctx.Err()
	}
	select {
	case err := <-r.result:
		return err
	case <-m.ended:
	}
	select {
	case err := <-r.result:
		return err
	default:
		return errEnded
	}
}

func (m *Match) addClient(c *client) error {
	if len(m.clients) >= m.cfg.MaxPlayers {
		return errFull
	}
	m.clients = append(m.clients, c)
	m.balanceBots(m.world)
	m.addPlayer(c)
	m.sendWelcome(c)
	m.playersDirty = true
	return nil
}

func (m *Match) mapFile() (MapFile, [32]byte) {
	if m.scenario != nil {
		name, data := m.scenario.Map()
		return MapFile{Name: name, Data: data}, sha256.Sum256(data)
	}
	return m.cfg.Maps[m.mapNow], m.hashes[m.mapNow]
}

func (m *Match) sendMap(c *client) {
	asked := c.takeAsked()
	if asked == ([32]byte{}) || c.mapSent {
		return
	}
	file, hash := m.mapFile()
	if asked != hash {
		return
	}
	if c.mayTakeMap != nil && !c.mayTakeMap() {
		c.askMap(asked)
		return
	}
	c.mapSent = true
	if file.Ready != nil {
		m.packed, m.packedHash = file.Ready.Packed, hash
	}
	if m.packedHash != hash {
		packed, err := mapfile.Pack(file.Data)
		if err != nil {
			m.cfg.Log.Warn("the map cannot be sent to players", "map", file.Name, "err", err)
		}
		m.packed, m.packedHash = packed, hash
	}
	c.send(protocol.Encode(&protocol.Map{Packed: m.packed}))
	m.sendWelcome(c)
	m.playersDirty = true
}

func (m *Match) sendWelcome(c *client) {
	msg := &protocol.Welcome{
		TickRate: sim.TickRate, Tick: m.world.Tick(), Night: m.cfg.Night,
		FragLimit: uint16(min(m.world.FragLimit, math.MaxUint16)),
		TimeLimit: uint16(min(m.world.TimeLimit, math.MaxUint16)),
		Removed:   m.goneForever,
	}
	file, hash := m.mapFile()
	msg.Map, msg.MapHash = file.Name, hash
	if m.scenario != nil {
		msg.Night = m.scenario.Night()
	}
	if c.player != nil {
		msg.PlayerID = c.player.ID
	}
	for _, b := range m.world.Movable() {
		msg.Bodies = append(msg.Bodies, m.world.State(b))
	}
	for _, b := range m.world.Turrets() {
		msg.Bodies = append(msg.Bodies, m.world.State(b))
	}
	for id := range m.extraBodies {
		if b := m.world.Body(id); b != nil {
			msg.Bodies = append(msg.Bodies, m.world.State(b))
		}
	}
	msg.Bodies = protocol.BodiesFor(msg.Bodies, msg.PlayerID)
	for _, p := range m.world.Pickups() {
		msg.Items = append(msg.Items, p.State())
	}
	c.send(protocol.Encode(msg))
}

func (m *Match) step() {
	m.dismissIdle()
	m.dropClients()
	if len(m.clients) == 0 || m.paused.Load() {
		return
	}
	for _, c := range m.clients {
		m.sendMap(c)
		for _, text := range c.takeChat() {
			if c.player == nil {
				continue
			}
			m.broadcast(&protocol.Chat{PlayerID: c.player.ID, Text: text})
		}
	}
	if m.breakLeft > 0 {
		for _, c := range m.clients {
			c.nextInput()
		}
		if m.breakLeft--; m.breakLeft == 0 && m.cfg.OneRound {
			m.over = true
		} else if m.breakLeft == 0 {
			m.round++
			if err := m.startRound(); err != nil {
				m.cfg.Log.Error("cannot start a round", "err", err)
				m.breakLeft = m.breakTicks()
			}
		}
		return
	}

	for _, c := range m.clients {
		if in := c.nextInput(); c.player != nil {
			m.world.SetControl(c.player, in.Control)
		}
	}
	frozen := m.scenario != nil && m.scenario.Frozen()
	if !frozen {
		m.world.Step()
	}
	if m.scripts != nil {
		m.scripts.Step()
		for _, text := range m.scripts.TakeMessages() {
			m.broadcast(&protocol.Chat{Text: text})
		}
	}
	if m.scenario != nil {
		if m.scenario.Stopped() {
			m.cfg.Log.Warn("the scenario is restarted")
			m.endRound()
			return
		}
		if w := m.scenario.World(); w != m.world {
			m.enter(w)
			return
		}
		m.seatSpectators()
	}
	if frozen {
		return
	}
	m.collect()

	ended := m.world.Ended()
	if ended || m.world.Tick()%snapshotEvery == 0 {
		m.sendSnapshot()
	}
	if m.world.Tick()%pingsEvery == 0 && !maps.Equal(m.pings(), m.sentPings) {
		m.playersDirty = true
	}
	if m.playersDirty || ended {
		m.sendPlayers()
	}
	if ended {
		m.endRound()
	}
}

func (m *Match) endRound() {
	m.breakLeft = m.breakTicks()
	m.broadcast(&protocol.RoundEnd{NextIn: uint16(m.cfg.Break.Seconds())})
}

func (m *Match) seatSpectators() {
	for _, c := range m.clients {
		if c.player == nil {
			if m.addPlayer(c); c.player != nil {
				m.sendWelcome(c)
				m.playersDirty = true
			}
		}
	}
}

func (m *Match) breakTicks() int { return max(1, int(m.cfg.Break.Seconds()*sim.TickRate)) }

func (m *Match) collect() {
	for _, r := range m.world.TakeRemoved() {
		m.removed = append(m.removed, r)
		if m.world.FromMap(r.ID) {
			m.goneForever = append(m.goneForever, r.ID)
		}
		delete(m.lastBodies, r.ID)
		delete(m.lastItems, r.ID)
		delete(m.extraBodies, r.ID)
	}
	for _, e := range m.world.TakeEvents() {
		if e.Type == sim.EventKill {
			m.playersDirty = true
		}
		m.events = append(m.events, e)
	}
}

func (m *Match) dismissIdle() {
	limit := int(m.cfg.IdleLimit.Seconds() * sim.TickRate)
	for _, c := range m.clients {
		if limit > 0 && c.idle >= limit {
			c.dismiss(protocol.Idle)
		}
	}
}

func (m *Match) dropClients() {
	before := len(m.clients)
	kept := m.clients[:0]
	for _, c := range m.clients {
		select {
		case <-c.quit:
			if p := c.player; p != nil && p.Local {
				m.world.SetControl(p, sim.Control{})
			} else if p != nil {
				m.keepScore(c)
				m.world.RemovePlayer(p)
			}
			m.playersDirty = true
			c.finish()
		default:
			kept = append(kept, c)
		}
	}
	clear(m.clients[len(kept):])
	if m.clients = kept; len(kept) < before {
		m.balanceBots(m.world)
	}
}

func (m *Match) broadcast(msg protocol.Message) {
	data := protocol.Encode(msg)
	for _, c := range m.clients {
		c.send(data)
	}
}

func (m *Match) pings() map[uint32]uint16 {
	pings := map[uint32]uint16{}
	for _, c := range m.clients {
		if c.player != nil {
			pings[c.player.ID] = min(c.applied.Ping, mostPing)
		}
	}
	return pings
}

func (m *Match) sendPlayers() {
	m.playersDirty, m.sentPings = false, m.pings()
	list := &protocol.Players{}
	for _, p := range m.world.Players() {
		list.Players = append(list.Players, protocol.Player{
			ID: p.ID, Nick: p.Nick, Class: p.Class, Skin: p.Skin, Team: uint8(p.Team),
			Bot: p.IsBot(), Score: int32(p.Score), Deaths: uint32(p.Deaths),
			Ping: m.sentPings[p.ID],
		})
	}
	m.broadcast(list)
}

func (m *Match) sendSnapshot() {
	s := &protocol.Snapshot{Tick: m.world.Tick(), Removed: m.removed, Events: m.events}
	addBody := func(b *sim.Body, always bool) {
		state := m.world.State(b)
		if always || m.lastBodies[b.ID] != state {
			m.lastBodies[b.ID] = state
			s.Bodies = append(s.Bodies, state)
		}
	}
	for _, b := range m.world.Movable() {
		addBody(b, b.Kind == sim.KindTank)
	}
	for _, b := range m.world.Turrets() {
		addBody(b, false)
	}
	for _, b := range m.world.TakeTouched() {
		m.extraBodies[b.ID] = struct{}{}
		addBody(b, false)
	}
	for id, p := range m.world.Pickups() {
		if state := p.State(); m.lastItems[id] != state {
			if !state.Visible {
				state.Pos, state.Dir = sim.Vec2{}, sim.Vec2{}
			}
			if m.lastItems[id] != state {
				m.lastItems[id] = state
				s.Items = append(s.Items, state)
			}
		}
	}
	for _, p := range m.world.Projectiles() {
		s.Projectiles = append(s.Projectiles, protocol.Projectile{
			ID: p.ID, Owner: p.OwnerID(), Serial: p.Serial(), Kind: p.Kind, Boosted: p.Boosted,
			Pos: p.Pos, Velocity: p.Dir.Mul(p.Speed), KindState: p.KindState(),
		})
	}
	for _, c := range m.clients {
		var me uint32
		if c.player != nil {
			me = c.player.ID
		}
		own := s.For(me)
		own.InputSeq = c.applied.Seq
		c.send(protocol.Encode(own))
	}
	m.removed, m.events = nil, nil
}

func (c *client) send(data []byte) {
	select {
	case c.out <- data:
	default:
		c.leave()
	}
}

func (c *client) finish() {
	if !c.finished {
		c.finished = true
		close(c.out)
	}
}

func (c *client) leave() { c.dismiss("") }

func (c *client) dismiss(why string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	select {
	case <-c.quit:
	default:
		c.why = why
		close(c.quit)
	}
}

func (c *client) reason() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.why
}
