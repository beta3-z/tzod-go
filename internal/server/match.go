package server

import (
	"cmp"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"tzod/internal/mapfile"
	"tzod/internal/protocol"
	"tzod/internal/sim"
)

const (
	snapshotEvery = 2   // ticks
	maxCatchUp    = 6   // ticks to simulate at once after a stall
	sendQueue     = 128 // messages, about four seconds
	maxInputs     = 4   // inputs waiting for their ticks, more only add latency
)

var (
	errFull  = errors.New("the server is full")
	errEnded = errors.New("the match is over")
)

// MapFile is a map with its name.
type MapFile struct {
	Name string
	Data []byte
}

// Scripts are the scripts of one round.
type Scripts interface {
	// Step is called after every tick of the world.
	Step()
	// TakeMessages returns texts to show to the players.
	TakeMessages() []string
	Close()
}

// Scenario is a script that chooses maps, creates players and decides when the
// game goes further.
type Scenario interface {
	Scripts
	World() *sim.World // changes when another map is loaded
	Map() (name string, data []byte)
	Night() bool
	Frozen() bool  // the world stands still
	Stopped() bool // the script does not run any more
}

// Config describes a match.
type Config struct {
	Maps []MapFile // are played one after another
	// StartScenario replaces the maps, bots and limits. It may be nil.
	StartScenario func() (Scenario, error)
	MaxPlayers    int
	// Password is asked from everybody who comes over the network. It may be
	// empty, then anyone can join.
	Password   string
	Bots       int
	Difficulty sim.Difficulty
	Roster     []Bot // replaces the two fields above, if it is not nil
	FragLimit  int
	TimeLimit  time.Duration
	Night      bool
	Seed       uint32
	// Break is the time between rounds, 8 seconds by default.
	Break time.Duration
	// StartScripts runs the scripts of a new round. It may be nil.
	StartScripts func(w *sim.World, m *mapfile.Map) (Scripts, error)
	Log          *slog.Logger
}

// Bot describes a player driven by the computer.
type Bot struct {
	Nick, Class, Skin string
	Team              int
	Difficulty        sim.Difficulty
}

// UsualBots returns bots with different names and colors.
func UsualBots(n int, d sim.Difficulty) []Bot {
	list := make([]Bot, n)
	for i := range list {
		list[i] = Bot{Nick: botNames[i%len(botNames)], Class: sim.DefaultTankClass, Skin: botSkins[i%len(botSkins)], Difficulty: d}
	}
	return list
}

// client is the match side of a connection.
type client struct {
	hello protocol.Hello
	out   chan []byte   // closed by the match when the client is dropped
	quit  chan struct{} // closed by the connection when it ends

	mu     sync.Mutex
	inputs []protocol.Input
	last   uint32 // number of the last input received
	chat   []string
	talk   bucket
	asked  [32]byte // hash of the map that the client does not have

	player  *sim.Player // used by the match only
	applied protocol.Input
	mapSent bool // in this round
}

func newClient(hello protocol.Hello) *client {
	return &client{hello: hello, out: make(chan []byte, sendQueue), quit: make(chan struct{}), talk: bucket{rate: chatRate, burst: chatBurst}}
}

// addInput queues an input. Extra inputs are dropped, so a flood does no harm.
func (c *client) addInput(in protocol.Input) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if in.Seq <= c.last {
		return
	}
	c.last = in.Seq
	c.inputs = append(c.inputs, in)
	if extra := len(c.inputs) - maxInputs; extra > 0 {
		c.inputs = append(c.inputs[:0], c.inputs[extra:]...)
	}
}

// nextInput returns the input for the next tick. If it is late, the player
// keeps doing the same.
func (c *client) nextInput() protocol.Input {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.inputs) > 0 {
		c.applied = c.inputs[0]
		c.inputs = append(c.inputs[:0], c.inputs[1:]...)
	}
	return c.applied
}

// addChat queues a text. If there are too many of them, the rest are dropped.
func (c *client) addChat(text string) {
	const maxWaiting = 3
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.chat) < maxWaiting && c.talk.allow(time.Now()) {
		c.chat = append(c.chat, text)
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

// Match runs rounds one after another. Everything but join and SetPaused
// happens in the Run goroutine.
type Match struct {
	cfg    Config
	key    protocol.Key // nil if there is no password
	hashes [][32]byte
	mapNow int // index in cfg.Maps
	paused atomic.Bool

	clients []*client
	joins   chan joinRequest
	ended   chan struct{}

	round     int
	world     *sim.World
	scripts   Scripts  // nil if there are none
	scenario  Scenario // the same as scripts, or nil
	breakLeft int      // ticks before the next round, 0 while playing

	goneForever  []uint32
	lastBodies   map[uint32]sim.BodyState
	lastItems    map[uint32]sim.ItemState
	extraBodies  map[uint32]struct{} // static bodies that differ from the map
	removed      []sim.Removed
	events       []sim.Event
	playersDirty bool

	packed     []byte // the last map that has been sent, empty if it cannot be
	packedHash [32]byte
}

type joinRequest struct {
	client *client
	result chan error
}

// NewMatch prepares the first round. It returns an error if any map is broken.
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

func newWorld(f MapFile, seed uint32) (*sim.World, *mapfile.Map, error) {
	data, err := mapfile.Parse(f.Data)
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

// startRound creates a new world and invites everybody to it.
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
	if m.cfg.StartScripts != nil {
		if m.scripts, err = m.cfg.StartScripts(w, data); err != nil {
			m.cfg.Log.Warn("scripts failed", "map", m.cfg.Maps[m.mapNow].Name, "err", err)
		}
	}
	m.enter(w)
	return nil
}

// enter moves all clients to a new world.
func (m *Match) enter(w *sim.World) {
	m.world, m.breakLeft = w, 0
	m.goneForever, m.removed, m.events = nil, nil, nil
	m.lastBodies, m.lastItems = map[uint32]sim.BodyState{}, map[uint32]sim.ItemState{}
	m.extraBodies = map[uint32]struct{}{}
	for _, c := range m.clients {
		c.player, c.mapSent = nil, false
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

// addPlayer gives a client someone to play for. A scenario creates players by
// itself: the first client takes its player, the others get similar ones.
func (m *Match) addPlayer(c *client) {
	if m.scenario == nil {
		c.player = m.world.AddPlayer(c.hello.Nick, c.hello.Class, c.hello.Skin, int(c.hello.Team))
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

// SetPaused stops or resumes the world. It is meant for a single player game.
func (m *Match) SetPaused(paused bool) { m.paused.Store(paused) }

// Run plays the match in real time until ctx is canceled.
func (m *Match) Run(ctx context.Context) {
	defer func() {
		close(m.ended)
		for _, c := range m.clients {
			close(c.out)
		}
		if m.scripts != nil {
			m.scripts.Close()
		}
	}()
	const tick = time.Second / sim.TickRate
	ticker := time.NewTicker(tick)
	defer ticker.Stop()
	next := time.Now().Add(tick)
	for {
		select {
		case <-ctx.Done():
			return
		case r := <-m.joins:
			r.result <- m.addClient(r.client)
		case <-ticker.C:
			for range maxCatchUp {
				if time.Until(next) > 0 {
					break
				}
				m.step()
				next = next.Add(tick)
			}
			if time.Since(next) > 0 {
				next = time.Now().Add(tick) // too far behind, slow down instead
			}
		}
	}
}

// join adds a client to the match.
func (m *Match) join(ctx context.Context, c *client) error {
	r := joinRequest{client: c, result: make(chan error, 1)}
	select {
	case m.joins <- r:
		return <-r.result
	case <-m.ended:
		return errEnded
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (m *Match) addClient(c *client) error {
	if len(m.clients) >= m.cfg.MaxPlayers {
		return errFull
	}
	m.addPlayer(c)
	m.clients = append(m.clients, c)
	m.sendWelcome(c)
	m.playersDirty = true
	return nil
}

// mapFile returns the map of the round and its hash.
func (m *Match) mapFile() (MapFile, [32]byte) {
	if m.scenario != nil {
		name, data := m.scenario.Map()
		return MapFile{Name: name, Data: data}, sha256.Sum256(data)
	}
	return m.cfg.Maps[m.mapNow], m.hashes[m.mapNow]
}

// sendMap gives the map to a client that has asked for it, once in a round.
func (m *Match) sendMap(c *client) {
	asked := c.takeAsked()
	if asked == ([32]byte{}) || c.mapSent {
		return
	}
	file, hash := m.mapFile()
	if asked != hash {
		return // it is the map of the previous round, the client will ask again
	}
	c.mapSent = true
	if m.packedHash != hash {
		packed, err := mapfile.Pack(file.Data)
		if err != nil {
			m.cfg.Log.Warn("the map cannot be sent to players", "map", file.Name, "err", err)
		}
		m.packed, m.packedHash = packed, hash
	}
	c.send(protocol.Encode(&protocol.Map{Packed: m.packed}))
	m.sendWelcome(c) // the client has skipped everything since the first one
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
		msg.Bodies = append(msg.Bodies, m.state(b))
	}
	for _, b := range m.world.Turrets() {
		msg.Bodies = append(msg.Bodies, m.state(b))
	}
	for id := range m.extraBodies {
		if b := m.world.Body(id); b != nil {
			msg.Bodies = append(msg.Bodies, m.state(b))
		}
	}
	for _, p := range m.world.Pickups() {
		msg.Items = append(msg.Items, p.State())
	}
	c.send(protocol.Encode(msg))
}

// step advances the world and sends the results.
func (m *Match) step() {
	m.dropClients()
	if len(m.clients) == 0 || m.paused.Load() {
		return
	}
	for _, c := range m.clients {
		m.sendMap(c)
		for _, text := range c.takeChat() {
			if c.player == nil {
				continue // a spectator, the scenario has no player for this client yet
			}
			m.broadcast(&protocol.Chat{PlayerID: c.player.ID, Text: text})
		}
	}
	if m.breakLeft > 0 {
		if m.breakLeft--; m.breakLeft == 0 {
			m.round++
			if err := m.startRound(); err != nil { // the maps have been checked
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
			// Nobody controls the game any more, so start from the beginning.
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

// seatSpectators finds players for clients if the scenario has added some.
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

// collect remembers what has happened for the next snapshot.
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

// dropClients removes players whose connection has ended.
func (m *Match) dropClients() {
	kept := m.clients[:0]
	for _, c := range m.clients {
		select {
		case <-c.quit:
			if p := c.player; p != nil && p.Local {
				m.world.SetControl(p, sim.Control{}) // the scenario needs this player
			} else if p != nil {
				m.world.RemovePlayer(p)
			}
			m.playersDirty = true
			close(c.out)
		default:
			kept = append(kept, c)
		}
	}
	clear(m.clients[len(kept):])
	m.clients = kept
}

func (m *Match) broadcast(msg protocol.Message) {
	data := protocol.Encode(msg)
	for _, c := range m.clients {
		c.send(data)
	}
}

func (m *Match) sendPlayers() {
	m.playersDirty = false
	list := &protocol.Players{}
	for _, p := range m.world.Players() {
		list.Players = append(list.Players, protocol.Player{
			ID: p.ID, Nick: p.Nick, Class: p.Class, Skin: p.Skin, Team: uint8(p.Team),
			Bot: p.IsBot(), Score: int32(p.Score), Deaths: uint32(p.Deaths),
		})
	}
	m.broadcast(list)
}

func (m *Match) sendSnapshot() {
	s := &protocol.Snapshot{Tick: m.world.Tick(), Removed: m.removed, Events: m.events}
	addBody := func(b *sim.Body, always bool) {
		state := m.state(b)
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
			// Items that are carried move all the time, but nobody sees them.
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
			Pos: p.Pos, Velocity: p.Dir.Mul(p.Speed), Aux: p.Aux(),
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

// state returns the body state that goes to the clients, with the weapon
// reload that they need to predict their own shots.
func (m *Match) state(b *sim.Body) sim.BodyState {
	state := b.State()
	state.Reload = m.world.ReloadTime(b)
	return state
}

// send queues a message. A client that does not keep up is disconnected:
// losing a message would leave it with a wrong world.
func (c *client) send(data []byte) {
	select {
	case c.out <- data:
	default:
		c.leave()
	}
}

// leave asks the match to drop the client.
func (c *client) leave() {
	c.mu.Lock()
	defer c.mu.Unlock()
	select {
	case <-c.quit:
	default:
		close(c.quit)
	}
}
