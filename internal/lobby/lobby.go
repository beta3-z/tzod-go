package lobby

import (
	"cmp"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"math/big"
	"runtime/debug"
	"slices"
	"sync/atomic"
	"time"

	"tzod/internal/protocol"
	"tzod/internal/sim"
)

const (
	tick           = 500 * time.Millisecond
	stalledAfter   = 5 * time.Second
	usualAway      = 30 * time.Second
	usualIdle      = 5 * time.Minute
	longestWarning = time.Minute
	fewRooms       = 3
	freeTries      = 10
	tryPause       = 10 * time.Second
	maxTried       = 4096

	minSeats, MaxSeats = 2, 16
	maxBots            = 8
	maxFrags           = 1000
	maxMinutes         = 60
	quickMinutes       = 10
	quickFrags         = 20
)

var errClosed = errors.New(protocol.LobbyClosed)

type Seat interface {
	Out() <-chan []byte
	Handle(m protocol.Message) bool
	Leave()
	Reason() string
}

type Match interface {
	Run(ctx context.Context) error
	Join(ctx context.Context, hello protocol.Hello, mayTakeMap func() bool) (Seat, error)
	Alive() bool
}

type Game struct {
	Quick    bool
	Settings protocol.RoomSettings
}

type Config struct {
	Maps       []string
	Start      func(Game) (Match, error)
	Rooms      int
	PerAddress int
	Away       time.Duration
	Idle       time.Duration
	Log        *slog.Logger
}

type Lobby struct {
	cfg    Config
	events chan func()
	ended  chan struct{}
	beat   atomic.Int64

	ctx     context.Context
	guests  map[[16]byte]*guest
	rooms   []*room
	games   map[*running]bool
	tries   map[string]*tries
	limit   int
	shut    bool
	changed bool
}

type guest struct {
	id      uint32
	token   [16]byte
	address string
	profile protocol.Profile
	team    uint8

	line   *connection
	came   time.Time
	since  time.Time
	active time.Time
	room   *room
	ready  bool
	plays  bool
	inside bool
	ending bool
	warned bool
}

type tries struct {
	left int
	at   time.Time
}

type running struct {
	match Match
	since time.Time
}

func (r *running) stalled(now time.Time) bool {
	if r.match == nil {
		return now.Sub(r.since) >= stalledAfter
	}
	return !r.match.Alive()
}

type room struct {
	id       uint32
	quick    bool
	password string
	settings protocol.RoomSettings
	owner    *guest
	members  []*guest
	removed  map[uint32]bool

	playing bool
	closed  bool
	match   Match
	stop    context.CancelFunc
}

func New(cfg Config) *Lobby {
	cfg.Away, cfg.Idle = cmp.Or(cfg.Away, usualAway), cmp.Or(cfg.Idle, usualIdle)
	if cfg.Log == nil {
		cfg.Log = slog.New(slog.DiscardHandler)
	}
	return &Lobby{cfg: cfg, events: make(chan func()), ended: make(chan struct{}), guests: map[[16]byte]*guest{}, games: map[*running]bool{}, tries: map[string]*tries{}, limit: cfg.Rooms}
}

func (l *Lobby) Alive() bool {
	select {
	case <-l.ended:
		return false
	default:
		return time.Since(time.Unix(0, l.beat.Load())) < stalledAfter
	}
}

func (l *Lobby) Run(ctx context.Context) (err error) {
	ctx, cancel := context.WithCancel(ctx)
	defer func() {
		if reason := recover(); reason != nil {
			err = fmt.Errorf("the lobby failed: %v", reason)
			l.cfg.Log.Error("the lobby failed", "err", reason, "stack", string(debug.Stack()))
		}
		cancel()
		close(l.ended)
		for _, g := range l.guests {
			if g.line != nil {
				g.line.dismiss(protocol.LobbyClosed)
			}
		}
	}()
	l.ctx = ctx
	ticker := time.NewTicker(tick)
	defer ticker.Stop()
	l.beat.Store(time.Now().UnixNano())
	for {
		select {
		case <-ctx.Done():
			return nil
		case event := <-l.events:
			event()
		case now := <-ticker.C:
			l.step(now)
		}
	}
}

func (l *Lobby) do(event func()) error {
	done := make(chan struct{})
	select {
	case l.events <- func() { event(); close(done) }:
	case <-l.ended:
		return errClosed
	}
	select {
	case <-done:
		return nil
	case <-l.ended:
		return errClosed
	}
}

func (l *Lobby) step(now time.Time) {
	stalled := false
	for game := range l.games {
		stalled = stalled || game.stalled(now)
	}
	if !stalled {
		l.beat.Store(now.UnixNano())
	}
	for _, g := range l.guests {
		if g.line == nil && now.Sub(g.since) >= l.cfg.Away {
			l.forget(g)
		}
	}
	for _, r := range slices.Clone(l.rooms) {
		l.wake(r, now)
	}
	l.dropOldTries(now)
	if !l.changed {
		return
	}
	l.changed = false
	list := protocol.Encode(l.list())
	for _, g := range l.guests {
		if g.line != nil && g.room == nil {
			g.line.send(list)
		}
	}
}

func (l *Lobby) wake(r *room, now time.Time) {
	g := r.owner
	if g == nil || g.line == nil || r.playing {
		return
	}
	left := l.cfg.Idle - now.Sub(g.active)
	switch {
	case left <= 0:
		l.expel(g, protocol.Idle)
	case left <= min(longestWarning, l.cfg.Idle/2) && !g.warned:
		g.warned = true
		g.tell(&protocol.Wake{Seconds: uint16((left + time.Second - 1) / time.Second)})
	}
}

func (g *guest) act() { g.active, g.warned = time.Now(), false }

func (r *room) full() bool { return len(r.members) >= int(r.settings.Seats) }

func (l *Lobby) list() *protocol.Rooms {
	m := &protocol.Rooms{Online: uint16(len(l.guests))}
	sorted := slices.SortedStableFunc(slices.Values(l.rooms), func(a, b *room) int {
		if a.full() != b.full() {
			if a.full() {
				return 1
			}
			return -1
		}
		return cmp.Compare(len(b.members), len(a.members))
	})
	for _, r := range sorted {
		m.Rooms = append(m.Rooms, protocol.RoomInfo{
			ID: r.id, Owner: r.ownerName(), Map: r.settings.Map, Players: uint8(len(r.members)),
			Seats: r.settings.Seats, Bots: r.settings.Bots, Quick: r.quick, Playing: r.playing, Locked: r.password != "",
		})
	}
	return m
}

func (r *room) ownerName() string {
	if r.quick || r.owner == nil {
		return ""
	}
	return protocol.Marked(r.owner.profile.Nick, r.owner.id)
}

func (l *Lobby) arrive(hello protocol.Hello, line *connection) (*guest, error) {
	g := l.guests[hello.Token]
	if g == nil {
		if l.shut {
			return nil, errors.New(protocol.NobodyNew)
		}
		if err := l.makePlace(line.address); err != nil {
			return nil, err
		}
		g = &guest{id: l.newMark(), address: line.address, came: time.Now()}
		rand.Read(g.token[:])
		l.guests[g.token] = g
		l.cfg.Log.Info("guest arrived", "guest", g.id, "remote", line.address)
	} else if g.line != nil {
		g.line.dismiss(protocol.OtherPlace)
	}
	g.line, g.inside, g.ending = line, false, false
	g.act()
	g.dress(protocol.Profile{Nick: hello.Nick, Class: hello.Class, Skin: hello.Skin})
	line.tell(&protocol.Session{Token: g.token, Guest: g.id, Maps: l.cfg.Maps})
	line.tell(l.list())
	l.changed = true
	if r := g.room; r != nil {
		l.show(r)
		l.enter(g)
	}
	return g, nil
}

func (l *Lobby) makePlace(address string) error {
	same := 0
	var away *guest
	for _, g := range l.guests {
		if address == "" || g.address != address {
			continue
		}
		same++
		if g.line == nil && (away == nil || g.since.Before(away.since)) {
			away = g
		}
	}
	crowded := l.cfg.PerAddress > 0 && same >= l.cfg.PerAddress
	if full := len(l.guests) >= l.mostGuests(); !crowded && !full {
		return nil
	} else if away == nil && full {
		return errors.New(protocol.Busy)
	} else if away == nil {
		return errors.New(protocol.Crowded)
	}
	l.forget(away)
	return nil
}

func (l *Lobby) mostGuests() int {
	const spare = 64
	return max(l.limit, len(l.rooms))*MaxSeats + spare
}

func (l *Lobby) newMark() uint32 {
	for {
		n, _ := rand.Int(rand.Reader, big.NewInt(1<<16-1))
		id := uint32(n.Int64()) + 1
		if l.guestByID(id) == nil {
			return id
		}
	}
}

func (l *Lobby) guestByID(id uint32) *guest {
	for _, g := range l.guests {
		if g.id == id {
			return g
		}
	}
	return nil
}

func (g *guest) dress(p protocol.Profile) {
	p.Nick, p.Skin = protocol.CleanNick(p.Nick), protocol.CleanText(p.Skin, protocol.MaxNick)
	if p.Class != sim.HeavyTankClass {
		p.Class = sim.DefaultTankClass
	}
	g.profile = p
}

func (l *Lobby) lost(g *guest, line *connection) {
	if g.line != line {
		return
	}
	g.line, g.since, g.ready, g.inside, g.ending = nil, time.Now(), false, false, false
	if g.room == nil {
		l.forget(g)
		return
	}
	l.show(g.room)
}

func (l *Lobby) forget(g *guest) {
	l.leave(g)
	g.line = nil
	delete(l.guests, g.token)
	l.changed = true
	l.cfg.Log.Info("guest left", "guest", g.id)
}

func (l *Lobby) take(g *guest, line *connection, m protocol.Message) {
	if g.line != line || l.guests[g.token] != g {
		return
	}
	g.act()
	switch m := m.(type) {
	case *protocol.Profile:
		g.dress(*m)
		if g.room != nil {
			l.changed = true
			l.show(g.room)
		}
	case *protocol.Order:
		if err := l.obey(g, m); err != nil {
			g.tell(&protocol.Notice{Text: err.Error()})
		}
	}
}

func (l *Lobby) obey(g *guest, o *protocol.Order) error {
	switch o.Action {
	case protocol.ActQuick:
		return l.quick(g)
	case protocol.ActCreate:
		return l.create(g, o.Settings)
	case protocol.ActJoin:
		return l.join(g, o.Target, protocol.CleanText(o.Password, protocol.MaxRoomPassword))
	case protocol.ActHere:
		return nil
	}
	r := g.room
	if r == nil {
		return errors.New(protocol.RoomGone)
	}
	switch o.Action {
	case protocol.ActLeave:
		l.leave(g)
		g.tell(&protocol.Room{})
		g.tell(l.list())
		return nil
	case protocol.ActEnter:
		g.plays = r.playing
		l.enter(g)
		return nil
	}
	anyone := o.Action == protocol.ActReady || o.Action == protocol.ActTeam
	anytime := o.Action == protocol.ActRemove || o.Action == protocol.ActLock || o.Action == protocol.ActClose
	switch {
	case r.quick:
		return errors.New(protocol.NotNow)
	case r.owner != g && !anyone:
		return errors.New(protocol.NotOwner)
	case r.playing && !anytime:
		return errors.New(protocol.NotNow)
	}
	switch o.Action {
	case protocol.ActReady:
		g.ready = o.On
	case protocol.ActTeam:
		if o.Target >= 1 && o.Target <= uint32(r.settings.Teams) {
			g.team = uint8(o.Target)
		}
	default:
		return l.rule(r, o)
	}
	l.show(r)
	return nil
}

func (l *Lobby) rule(r *room, o *protocol.Order) error {
	switch o.Action {
	case protocol.ActChange:
		l.change(r, o.Settings)
	case protocol.ActReset:
		r.password = ""
		clear(r.removed)
		r.unready()
		l.change(r, o.Settings)
	case protocol.ActLock:
		r.password = protocol.CleanText(o.Password, protocol.MaxRoomPassword)
		l.changed = true
		l.show(r)
	case protocol.ActStart:
		if ready, needed := r.readiness(); ready < needed {
			return errors.New(protocol.NotReady)
		}
		l.start(r)
	case protocol.ActClose:
		l.expel(r.owner, "")
		l.dissolve(r, protocol.ClosedByOwner)
	case protocol.ActRemove:
		i := slices.IndexFunc(r.members, func(g *guest) bool { return g.id == o.Target && g != r.owner })
		if i < 0 {
			return nil
		}
		g := r.members[i]
		r.removed[g.id] = true
		l.expel(g, protocol.Removed)
	}
	return nil
}

func (l *Lobby) change(r *room, s protocol.RoomSettings) {
	s = l.clean(s)
	s.Seats = max(s.Seats, uint8(len(r.members)))
	if s != r.settings {
		r.settings = s
		r.unready()
		r.seatTeams()
	}
	l.changed = true
	l.show(r)
}

func (r *room) seatTeams() {
	for _, g := range r.members {
		if g.team > r.settings.Teams {
			g.team = 0
		}
	}
	for _, g := range r.members {
		if g.team == 0 {
			g.team = r.smallestTeam()
		}
	}
}

func (r *room) smallestTeam() uint8 {
	if r.settings.Teams == 0 {
		return 0
	}
	sizes := make([]int, r.settings.Teams)
	for _, g := range r.members {
		if g.team > 0 {
			sizes[g.team-1]++
		}
	}
	return uint8(slices.Index(sizes, slices.Min(sizes)) + 1)
}

func (r *room) readiness() (ready, needed int) {
	present := 0
	for _, g := range r.members {
		if g.line == nil {
			continue
		}
		present++
		if g.ready || g == r.owner {
			ready++
		}
	}
	return ready, protocol.ReadyNeeded(present)
}

func (l *Lobby) clean(s protocol.RoomSettings) protocol.RoomSettings {
	if int(s.Map) >= len(l.cfg.Maps) {
		s.Map = 0
	}
	s.Seats = min(max(s.Seats, minSeats), MaxSeats)
	s.Bots, s.Difficulty = min(s.Bots, maxBots), min(s.Difficulty, uint8(sim.Hard))
	if s.Teams = min(s.Teams, sim.MaxTeam); s.Teams == 1 {
		s.Teams = 0
	}
	s.Frags, s.Minutes = min(s.Frags, maxFrags), min(s.Minutes, maxMinutes)
	if s.Frags == 0 && s.Minutes == 0 {
		s.Minutes = quickMinutes
	}
	return s
}

func (r *room) unready() {
	for _, g := range r.members {
		g.ready = false
	}
}

func (l *Lobby) quick(g *guest) error {
	if g.room != nil && g.room.quick {
		return nil
	}
	var best *room
	for _, r := range l.rooms {
		if r.quick && !r.full() && (best == nil || len(r.members) > len(best.members)) {
			best = r
		}
	}
	if best == nil {
		best = l.open(g, true, protocol.RoomSettings{Seats: MaxSeats, Difficulty: uint8(sim.Medium), Frags: quickFrags, Minutes: quickMinutes})
		l.start(best)
	}
	l.settle(g, best)
	return nil
}

func (l *Lobby) create(g *guest, s protocol.RoomSettings) error {
	if err := l.mayOpen(g); err != nil {
		return err
	}
	l.settle(g, l.open(g, false, l.clean(s)))
	return nil
}

func (l *Lobby) mayOpen(g *guest) error {
	all, neighbour := 0, false
	for _, r := range l.rooms {
		if r.quick || r == g.room && len(r.members) == 1 {
			continue
		}
		all++
		if g.address != "" && r.owner != g && r.owner.address == g.address {
			neighbour = true
		}
	}
	if free := l.limit - all; free <= 0 || neighbour && free < fewRooms {
		return errors.New(protocol.NoRooms)
	}
	return nil
}

func (l *Lobby) open(g *guest, quick bool, s protocol.RoomSettings) *room {
	r := &room{quick: quick, settings: s, removed: map[uint32]bool{}}
	for r.id == 0 || slices.ContainsFunc(l.rooms, func(other *room) bool { return other.id == r.id }) {
		n, _ := rand.Int(rand.Reader, big.NewInt(1<<31))
		r.id = uint32(n.Int64())
	}
	l.rooms = append(l.rooms, r)
	l.cfg.Log.Info("room opened", "room", r.id, "quick", quick, "guest", g.id)
	return r
}

func (l *Lobby) join(g *guest, id uint32, password string) error {
	i := slices.IndexFunc(l.rooms, func(r *room) bool { return r.id == id })
	switch {
	case i < 0:
		return errors.New(protocol.RoomGone)
	case l.rooms[i] == g.room:
		return nil
	case l.rooms[i].removed[g.id]:
		return errors.New(protocol.Removed)
	case l.rooms[i].full():
		return errors.New(protocol.RoomFull)
	}
	if err := l.unlock(l.rooms[i], g.address, password, time.Now()); err != nil {
		return err
	}
	l.settle(g, l.rooms[i])
	return nil
}

func (l *Lobby) unlock(r *room, address, password string, now time.Time) error {
	if r.password == "" {
		return nil
	}
	t := l.tries[address]
	if t == nil {
		if len(l.tries) >= maxTried {
			l.forgetTries(now)
		}
		t = &tries{freeTries, now}
		l.tries[address] = t
	}
	if back := int(now.Sub(t.at) / tryPause); back > 0 {
		t.left, t.at = min(freeTries, t.left+back), now
	}
	if t.left == 0 {
		return errors.New(protocol.TooManyTries)
	}
	if subtle.ConstantTimeCompare([]byte(r.password), []byte(password)) == 1 {
		return nil
	}
	t.left--
	return errors.New(protocol.RoomLocked)
}

func (l *Lobby) dropOldTries(now time.Time) {
	maps.DeleteFunc(l.tries, func(_ string, t *tries) bool { return now.Sub(t.at) >= freeTries*tryPause })
}

func (l *Lobby) forgetTries(now time.Time) {
	l.dropOldTries(now)
	if len(l.tries) < maxTried {
		return
	}
	var quietest string
	var most *tries
	for address, t := range l.tries {
		if most == nil || t.left > most.left || t.left == most.left && t.at.Before(most.at) {
			quietest, most = address, t
		}
	}
	delete(l.tries, quietest)
}

func (l *Lobby) settle(g *guest, r *room) {
	l.leave(g)
	g.room, g.ready, g.plays, g.team = r, false, r.playing, r.smallestTeam()
	r.members = append(r.members, g)
	if r.owner == nil && !r.quick {
		r.owner = g
	}
	l.changed = true
	l.show(r)
	l.enter(g)
}

func (l *Lobby) leave(g *guest) {
	r := g.room
	if r == nil {
		return
	}
	g.room, g.ready, g.plays, g.inside, g.team = nil, false, false, false, 0
	if g.line != nil {
		g.line.place(nil, protocol.Hello{})
	}
	g.endVisit()
	r.members = slices.DeleteFunc(r.members, func(m *guest) bool { return m == g })
	l.changed = true
	if len(r.members) == 0 {
		l.close(r)
		return
	}
	if r.owner == g {
		r.owner = r.members[max(0, slices.IndexFunc(r.members, func(m *guest) bool { return m.line != nil }))]
		r.owner.act()
	}
	l.show(r)
}

func (l *Lobby) expel(g *guest, why string) {
	l.leave(g)
	g.tell(&protocol.Room{})
	g.tell(l.list())
	if why != "" {
		g.tell(&protocol.Notice{Text: why})
	}
}

func (l *Lobby) dissolve(r *room, why string) {
	members := r.members
	r.members = nil
	l.close(r)
	for _, g := range members {
		l.expel(g, why)
	}
}

func (l *Lobby) close(r *room) {
	if r.closed {
		return
	}
	r.closed = true
	if r.stop != nil {
		r.stop()
	}
	l.rooms = slices.DeleteFunc(l.rooms, func(other *room) bool { return other == r })
	l.changed = true
	l.cfg.Log.Info("room closed", "room", r.id)
}

func (l *Lobby) show(r *room) {
	m := &protocol.Room{ID: r.id, Quick: r.quick, Playing: r.playing, Locked: r.password != "", Settings: r.settings}
	if r.owner != nil {
		m.Owner = r.owner.id
	}
	for _, g := range r.members {
		m.Members = append(m.Members, protocol.Member{
			ID: g.id, Nick: g.profile.Nick, Class: g.profile.Class, Skin: g.profile.Skin,
			Team: g.team, Ready: g.ready, Away: g.line == nil,
		})
	}
	data := protocol.Encode(m)
	for _, g := range r.members {
		if g.line != nil {
			g.line.send(data)
		}
	}
}

func (g *guest) tell(m protocol.Message) {
	if g.line != nil {
		g.line.tell(m)
	}
}

func (g *guest) endVisit() {
	if g.ending {
		g.ending = false
		g.tell(&protocol.Outside{})
	}
}

func (l *Lobby) enter(g *guest) {
	r := g.room
	if g.line == nil || g.inside || !g.plays || r.match == nil {
		return
	}
	g.inside = true
	p := g.profile
	g.line.place(r.match, protocol.Hello{Token: g.token, Nick: protocol.Marked(p.Nick, g.id), Class: p.Class, Skin: p.Skin, Team: g.team})
}

func (l *Lobby) start(r *room) {
	r.playing = true
	for _, g := range r.members {
		g.plays = g.ready || g == r.owner
	}
	l.changed = true
	l.show(r)
	ctx, stop := context.WithCancel(l.ctx)
	r.stop = stop
	game, run := Game{Quick: r.quick, Settings: r.settings}, &running{since: time.Now()}
	l.games[run] = true
	go func() {
		defer stop()
		m, err := l.prepare(game)
		if err == nil {
			l.do(func() { run.match = m; l.started(r, m) })
			err = m.Run(ctx)
		}
		l.do(func() { delete(l.games, run); l.over(r, err) })
	}()
}

func (l *Lobby) prepare(game Game) (m Match, err error) {
	defer func() {
		if reason := recover(); reason != nil {
			err = fmt.Errorf("the match failed to start: %v", reason)
			l.cfg.Log.Error("the match failed to start", "err", reason, "stack", string(debug.Stack()))
		}
	}()
	return l.cfg.Start(game)
}

func (l *Lobby) started(r *room, m Match) {
	if r.closed {
		return
	}
	r.match = m
	for _, g := range r.members {
		l.enter(g)
	}
}

func (l *Lobby) over(r *room, err error) {
	if r.closed {
		return
	}
	r.match, r.stop, r.playing = nil, nil, false
	r.unready()
	for _, g := range r.members {
		g.inside, g.plays = false, false
		g.act()
	}
	l.changed = true
	if err != nil {
		l.cfg.Log.Error("the game of a room failed", "room", r.id, "err", err)
	}
	if r.quick {
		l.dissolve(r, protocol.GameFailed)
		return
	}
	l.show(r)
	for _, g := range r.members {
		g.endVisit()
		if err != nil {
			g.tell(&protocol.Notice{Text: protocol.GameFailed})
		}
	}
}

func (l *Lobby) stoodUp(g *guest, line *connection, left *target, why string) {
	playing := line.giveUp(left) && g.line == line && g.room != nil && g.room.match == left.match
	if playing && why == "" && !left.match.Alive() {
		g.ending = true
		return
	}
	line.tell(&protocol.Outside{Reason: why})
	if !playing {
		return
	}
	g.inside, g.plays = false, false
	g.act()
	if why == protocol.Idle {
		l.leave(g)
		g.tell(&protocol.Room{})
		g.tell(l.list())
	}
}
