package lobby

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"tzod/internal/protocol"
	"tzod/internal/sim"
)

type fakeSeat struct {
	out  chan []byte
	once sync.Once
	why  string
	got  chan protocol.Message
}

func (s *fakeSeat) Out() <-chan []byte { return s.out }
func (s *fakeSeat) Handle(m protocol.Message) bool {
	s.got <- m
	return true
}
func (s *fakeSeat) Leave()         { s.finish("") }
func (s *fakeSeat) Reason() string { return s.why }
func (s *fakeSeat) finish(why string) {
	s.once.Do(func() { s.why = why; close(s.out) })
}

type fakeMatch struct {
	game   Game
	end    chan error
	mu     sync.Mutex
	seats  map[string]*fakeSeat
	hellos []protocol.Hello
	stuck  atomic.Bool
	ended  atomic.Bool
}

func (m *fakeMatch) Run(ctx context.Context) error {
	var err error
	select {
	case <-ctx.Done():
	case err = <-m.end:
	}
	m.ended.Store(true)
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, s := range m.seats {
		s.finish("")
	}
	return err
}

func (m *fakeMatch) Join(_ context.Context, hello protocol.Hello, _ func() bool) (Seat, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s := &fakeSeat{out: make(chan []byte, 8), got: make(chan protocol.Message, 8)}
	m.seats[hello.Nick] = s
	m.hellos = append(m.hellos, hello)
	s.out <- protocol.Encode(&protocol.Welcome{Map: "x"})
	return s, nil
}

func (m *fakeMatch) Alive() bool { return !m.stuck.Load() && !m.ended.Load() }

func (m *fakeMatch) seat(nick string) *fakeSeat {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.seats[nick]
}

type fakeLine struct {
	in      chan protocol.Message
	out     chan protocol.Message
	address string
	ping    time.Duration
}

func (l *fakeLine) Read(ctx context.Context) (protocol.Message, error) {
	select {
	case m, ok := <-l.in:
		if !ok {
			return nil, io.EOF
		}
		return m, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (l *fakeLine) Write(ctx context.Context, data []byte) error {
	m, err := protocol.Decode(data)
	if err != nil {
		return err
	}
	select {
	case l.out <- m:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (l *fakeLine) MayTakeMap() bool { return true }
func (l *fakeLine) Address() string  { return l.address }
func (l *fakeLine) Ping(context.Context) (time.Duration, error) {
	if l.ping == 0 {
		return 0, errors.New("no answer")
	}
	return l.ping, nil
}

type world struct {
	t       *testing.T
	lobby   *Lobby
	matches chan *fakeMatch
	ended   chan error
}

func newWorld(t *testing.T, cfg Config) *world {
	t.Helper()
	w := &world{t: t, matches: make(chan *fakeMatch, 16), ended: make(chan error, 1)}
	cfg.Maps = []string{"a", "b", "c"}
	if cfg.Rooms == 0 {
		cfg.Rooms = 4
	}
	if cfg.Start == nil {
		cfg.Start = func(g Game) (Match, error) {
			m := &fakeMatch{game: g, end: make(chan error, 1), seats: map[string]*fakeSeat{}}
			w.matches <- m
			return m, nil
		}
	}
	w.lobby = New(cfg)
	ctx, stop := context.WithCancel(t.Context())
	go func() { w.ended <- w.lobby.Run(ctx) }()
	t.Cleanup(stop)
	return w
}

type person struct {
	t     *testing.T
	nick  string
	line  *fakeLine
	me    *protocol.Session
	ended chan error
}

func (w *world) dial(address string, hello protocol.Hello) *person {
	p := &person{t: w.t, nick: hello.Nick, line: &fakeLine{in: make(chan protocol.Message), out: make(chan protocol.Message, 256), address: address}, ended: make(chan error, 1)}
	go func() { p.ended <- w.lobby.Serve(w.t.Context(), hello, p.line) }()
	return p
}

func (w *world) come(nick string) *person { return w.comeFrom("", nick, [16]byte{}) }

func (w *world) comeFrom(address, nick string, token [16]byte) *person {
	w.t.Helper()
	p := w.dial(address, protocol.Hello{Nick: nick, Token: token})
	p.me = until(p, "session", func(*protocol.Session) bool { return true })
	return p
}

func (p *person) order(o protocol.Order) {
	p.t.Helper()
	select {
	case p.line.in <- &o:
	case <-time.After(5 * time.Second):
		p.t.Fatalf("%s cannot send %+v", p.nick, o)
	}
}

func (p *person) close() error {
	close(p.line.in)
	return p.end()
}

func (p *person) end() error {
	p.t.Helper()
	select {
	case err := <-p.ended:
		return err
	case <-time.After(5 * time.Second):
		p.t.Fatalf("%s is still connected", p.nick)
		return nil
	}
}

func until[T protocol.Message](p *person, what string, ok func(T) bool) T {
	p.t.Helper()
	timer := time.After(5 * time.Second)
	for {
		select {
		case m := <-p.line.out:
			if m, match := m.(T); match && ok(m) {
				return m
			}
		case <-timer:
			p.t.Fatalf("%s: no %s", p.nick, what)
		}
	}
}

func (p *person) notice(want string) {
	p.t.Helper()
	if n := until(p, want, func(*protocol.Notice) bool { return true }); n.Text != want {
		p.t.Errorf("%s: got %q, want %q", p.nick, n.Text, want)
	}
}

func (p *person) create(s protocol.RoomSettings) *protocol.Room {
	p.t.Helper()
	p.order(protocol.Order{Action: protocol.ActCreate, Settings: s})
	return until(p, "own room", func(r *protocol.Room) bool { return r.ID != 0 && r.Owner == p.me.Guest })
}

func (p *person) join(id uint32) *protocol.Room {
	p.t.Helper()
	p.order(protocol.Order{Action: protocol.ActJoin, Target: id})
	return until(p, "room", func(r *protocol.Room) bool { return r.ID == id })
}

func (w *world) match() *fakeMatch {
	w.t.Helper()
	select {
	case m := <-w.matches:
		return m
	case <-time.After(5 * time.Second):
		w.t.Fatal("no match")
		return nil
	}
}

func anyWelcome(*protocol.Welcome) bool { return true }

func TestOnlyTheOwnerRules(t *testing.T) {
	t.Parallel()
	w := newWorld(t, Config{})
	owner, member, stranger := w.come("owner"), w.come("member"), w.come("stranger")
	room := owner.create(protocol.RoomSettings{Seats: 4})
	member.join(room.ID)
	for _, o := range []protocol.Order{
		{Action: protocol.ActChange, Target: owner.me.Guest, Settings: protocol.RoomSettings{Map: 2, Bots: 5}},
		{Action: protocol.ActLock, Password: "mine"},
		{Action: protocol.ActReset},
		{Action: protocol.ActStart, Target: owner.me.Guest},
		{Action: protocol.ActRemove, Target: owner.me.Guest},
		{Action: 200, Target: owner.me.Guest, On: true},
	} {
		member.order(o)
		member.notice(protocol.NotOwner)
		o.Target = room.ID
		stranger.order(o)
		stranger.notice(protocol.RoomGone)
	}
	stranger.order(protocol.Order{Action: protocol.ActReady, Target: member.me.Guest, On: true})
	stranger.notice(protocol.RoomGone)
	owner.order(protocol.Order{Action: protocol.ActReady, Target: member.me.Guest, On: true})
	r := until(owner, "answer", func(r *protocol.Room) bool { return len(r.Members) == 2 && r.Members[0].Ready })
	if r.Members[1].Ready || r.Settings != room.Settings || r.Playing || r.Owner != owner.me.Guest {
		t.Errorf("got %+v", r)
	}
	owner.order(protocol.Order{Action: protocol.ActStart})
	owner.notice(protocol.NotReady)
	if len(w.matches) != 0 {
		t.Error("a match has started")
	}
}

func TestRoomFromStartToEnd(t *testing.T) {
	t.Parallel()
	w := newWorld(t, Config{})
	owner, member := w.come("owner"), w.come("member")
	settings := protocol.RoomSettings{Map: 2, Seats: 3, Bots: 1, Teams: 3, Frags: 5, Heavy: true}
	room := owner.create(settings)
	member.join(room.ID)
	member.order(protocol.Order{Action: protocol.ActTeam, Target: 3})
	member.order(protocol.Order{Action: protocol.ActReady, On: true})
	until(owner, "readiness", func(r *protocol.Room) bool {
		return len(r.Members) == 2 && r.Members[1].Ready && r.Members[1].Team == 3
	})
	owner.order(protocol.Order{Action: protocol.ActStart})
	m := w.match()
	if m.game.Quick || m.game.Settings != settings {
		t.Errorf("game %+v", m.game)
	}
	for _, p := range []*person{owner, member} {
		until(p, "game", anyWelcome)
	}
	for _, a := range []protocol.Action{protocol.ActChange, protocol.ActStart, protocol.ActReady, protocol.ActTeam} {
		owner.order(protocol.Order{Action: a})
		owner.notice(protocol.NotNow)
	}
	late := w.come("late")
	late.join(room.ID)
	until(late, "running game", anyWelcome)

	seat := m.seat(protocol.Marked("member", member.me.Guest))
	if seat == nil {
		t.Fatalf("nicks in the match: %+v", m.hellos)
	}
	member.line.in <- &protocol.Input{Seq: 7}
	if got := (<-seat.got).(*protocol.Input); got.Seq != 7 {
		t.Errorf("got %+v", got)
	}
	m.end <- nil
	for _, p := range []*person{owner, member, late} {
		until(p, "end", func(o *protocol.Outside) bool { return o.Reason == "" })
	}
	member.line.in <- &protocol.Input{Seq: 8}
	owner.order(protocol.Order{Action: protocol.ActStart})
	owner.notice(protocol.NotReady)
	member.order(protocol.Order{Action: protocol.ActReady, On: true})
	late.order(protocol.Order{Action: protocol.ActReady, On: true})
	until(owner, "readiness", func(r *protocol.Room) bool { return !r.Playing && r.Members[1].Ready && r.Members[2].Ready })
	owner.order(protocol.Order{Action: protocol.ActStart})
	w.match()
	for _, p := range []*person{owner, member, late} {
		until(p, "second game", anyWelcome)
	}
}

func TestSettingsAreCleaned(t *testing.T) {
	t.Parallel()
	w := newWorld(t, Config{})
	owner := w.come("owner")
	room := owner.create(protocol.RoomSettings{Map: 60000, Seats: 255, Bots: 255, Difficulty: 255, Teams: 255, Frags: 65535, Minutes: 65535})
	if want := (protocol.RoomSettings{Seats: MaxSeats, Bots: maxBots, Difficulty: 2, Teams: sim.MaxTeam, Frags: maxFrags, Minutes: maxMinutes}); room.Settings != want {
		t.Errorf("got %+v", room.Settings)
	}
	w.come("a").join(room.ID)
	w.come("b").join(room.ID)
	owner.order(protocol.Order{Action: protocol.ActChange, Settings: protocol.RoomSettings{Seats: 0}})
	r := until(owner, "settings", func(r *protocol.Room) bool { return r.Settings.Bots == 0 })
	if r.Settings.Seats != 3 || r.Settings.Minutes == 0 {
		t.Errorf("got %+v", r.Settings)
	}
}

func TestReturnAfterALostConnection(t *testing.T) {
	t.Parallel()
	w := newWorld(t, Config{Away: time.Second})
	owner, member := w.come("owner"), w.come("member")
	room := owner.create(protocol.RoomSettings{})
	member.join(room.ID)
	member.order(protocol.Order{Action: protocol.ActReady, On: true})
	until(owner, "readiness", func(r *protocol.Room) bool { return len(r.Members) == 2 && r.Members[1].Ready })
	owner.order(protocol.Order{Action: protocol.ActStart})
	until(member, "game", anyWelcome)
	member.close()
	until(owner, "an empty place", func(r *protocol.Room) bool { return r.Members[1].Away })

	thief := w.comeFrom("", "member", [16]byte{1})
	if thief.me.Guest == member.me.Guest || thief.me.Token == [16]byte{1} {
		t.Error("a made up token is accepted")
	}
	back := w.comeFrom("", "member", member.me.Token)
	if back.me.Guest != member.me.Guest {
		t.Error("the guest is another one")
	}
	until(back, "the same game", anyWelcome)
	until(owner, "the player", func(r *protocol.Room) bool { return !r.Members[1].Away })

	twin := w.comeFrom("", "member", member.me.Token)
	if err := back.end(); err == nil || err.Error() != protocol.OtherPlace {
		t.Errorf("the old connection ends with %v", err)
	}
	until(twin, "the same game again", anyWelcome)
	twin.close()
	until(owner, "one member", func(r *protocol.Room) bool { return len(r.Members) == 1 })
	if again := w.comeFrom("", "member", member.me.Token); again.me.Guest == member.me.Guest {
		t.Error("the guest is kept for ever")
	}
}

func TestOwnerLeaves(t *testing.T) {
	t.Parallel()
	w := newWorld(t, Config{})
	owner, away, member := w.come("owner"), w.come("away"), w.come("member")
	room := owner.create(protocol.RoomSettings{Seats: 4})
	away.join(room.ID)
	member.join(room.ID)
	away.close()
	until(owner, "an empty place", func(r *protocol.Room) bool { return len(r.Members) == 3 && r.Members[1].Away })
	owner.order(protocol.Order{Action: protocol.ActLeave})
	until(owner, "no room", func(r *protocol.Room) bool { return r.ID == 0 })
	until(member, "own room", func(r *protocol.Room) bool { return r.Owner == member.me.Guest })
	member.order(protocol.Order{Action: protocol.ActRemove, Target: away.me.Guest})
	until(member, "no others", func(r *protocol.Room) bool { return len(r.Members) == 1 })
	member.order(protocol.Order{Action: protocol.ActLeave})
	until(owner, "an empty list", func(r *protocol.Rooms) bool { return len(r.Rooms) == 0 })
}

func TestRemovedMemberStaysOut(t *testing.T) {
	t.Parallel()
	w := newWorld(t, Config{})
	owner, member := w.come("owner"), w.come("member")
	room := owner.create(protocol.RoomSettings{})
	member.join(room.ID)
	owner.order(protocol.Order{Action: protocol.ActRemove, Target: member.me.Guest})
	member.notice(protocol.Removed)
	member.order(protocol.Order{Action: protocol.ActJoin, Target: room.ID})
	member.notice(protocol.Removed)
	w.come("other").join(room.ID)
}

func TestFullAndClosedRooms(t *testing.T) {
	t.Parallel()
	w := newWorld(t, Config{})
	owner, member, late := w.come("owner"), w.come("member"), w.come("late")
	room := owner.create(protocol.RoomSettings{Seats: 2})
	member.join(room.ID)
	late.order(protocol.Order{Action: protocol.ActJoin, Target: room.ID})
	late.notice(protocol.RoomFull)
	late.order(protocol.Order{Action: protocol.ActJoin, Target: room.ID + 1})
	late.notice(protocol.RoomGone)
	own := late.create(protocol.RoomSettings{})
	late.order(protocol.Order{Action: protocol.ActJoin, Target: room.ID})
	late.notice(protocol.RoomFull)
	member.order(protocol.Order{Action: protocol.ActLeave})
	until(owner, "a free place", func(r *protocol.Room) bool { return len(r.Members) == 1 })
	late.join(room.ID)
	member.order(protocol.Order{Action: protocol.ActJoin, Target: own.ID})
	member.notice(protocol.RoomGone)
}

func TestReturnToTheRunningGame(t *testing.T) {
	t.Parallel()
	w := newWorld(t, Config{})
	owner := w.come("owner")
	owner.create(protocol.RoomSettings{})
	owner.order(protocol.Order{Action: protocol.ActStart})
	until(owner, "game", anyWelcome)
	w.match().seat(protocol.Marked("owner", owner.me.Guest)).finish("")
	until(owner, "the end", func(*protocol.Outside) bool { return true })
	owner.order(protocol.Order{Action: protocol.ActEnter})
	until(owner, "the same game", anyWelcome)
}

func TestGameThatCannotStart(t *testing.T) {
	t.Parallel()
	for name, start := range map[string]func(Game) (Match, error){
		"error": func(Game) (Match, error) { return nil, errors.New("no map") },
		"panic": func(Game) (Match, error) { panic("a mistake") },
	} {
		w := newWorld(t, Config{Start: start})
		owner := w.come(name)
		owner.create(protocol.RoomSettings{})
		owner.order(protocol.Order{Action: protocol.ActStart})
		owner.notice(protocol.GameFailed)
		owner.order(protocol.Order{Action: protocol.ActReady, On: true})
		until(owner, "the room", func(r *protocol.Room) bool { return !r.Playing && r.Members[0].Ready })
	}
}

func TestRoomClosedBeforeTheGameStarts(t *testing.T) {
	t.Parallel()
	release, stopped := make(chan struct{}), make(chan error, 1)
	w := newWorld(t, Config{Start: func(g Game) (Match, error) {
		<-release
		return stopping{&fakeMatch{end: make(chan error, 1)}, stopped}, nil
	}})
	owner := w.come("owner")
	owner.create(protocol.RoomSettings{})
	owner.order(protocol.Order{Action: protocol.ActStart})
	owner.order(protocol.Order{Action: protocol.ActLeave})
	until(owner, "no room", func(r *protocol.Room) bool { return r.ID == 0 })
	close(release)
	select {
	case <-stopped:
	case <-time.After(5 * time.Second):
		t.Error("the match of a closed room runs")
	}
}

type stopping struct {
	*fakeMatch
	stopped chan error
}

func (m stopping) Run(ctx context.Context) error {
	err := m.fakeMatch.Run(ctx)
	m.stopped <- err
	return err
}

func TestNamesAreCleaned(t *testing.T) {
	t.Parallel()
	w := newWorld(t, Config{})
	p := w.dial("", protocol.Hello{Nick: "  \x1b" + strings.Repeat("Ж", 100), Class: "boss", Skin: "\x00red"})
	p.me = until(p, "session", func(*protocol.Session) bool { return true })
	m := p.create(protocol.RoomSettings{}).Members[0]
	if m.Nick != strings.Repeat("Ж", protocol.MaxNick) || m.Class != "default" || m.Skin != "red" {
		t.Errorf("got %+v", m)
	}
	p.line.in <- &protocol.Profile{Nick: "new\n", Class: "heavy"}
	m = until(p, "new name", func(r *protocol.Room) bool { return r.Members[0].Class == "heavy" }).Members[0]
	if m.Nick != "new" {
		t.Errorf("got %+v", m)
	}
}

func TestHealthOfTheLobby(t *testing.T) {
	t.Parallel()
	w := newWorld(t, Config{})
	owner := w.come("owner")
	if !w.lobby.Alive() {
		t.Error("a new lobby is not alive")
	}
	owner.create(protocol.RoomSettings{})
	owner.order(protocol.Order{Action: protocol.ActStart})
	m := w.match()
	m.stuck.Store(true)
	for start := time.Now(); w.lobby.Alive(); time.Sleep(50 * time.Millisecond) {
		if time.Since(start) > 2*stalledAfter {
			t.Fatal("a match that hangs is not noticed")
		}
	}
	m.stuck.Store(false)
	for start := time.Now(); !w.lobby.Alive(); time.Sleep(50 * time.Millisecond) {
		if time.Since(start) > stalledAfter {
			t.Fatal("the lobby does not recover")
		}
	}
}

func TestFailedLobbyEnds(t *testing.T) {
	t.Parallel()
	w := newWorld(t, Config{})
	p := w.come("a")
	if err := w.lobby.do(func() { panic("a mistake") }); !errors.Is(err, errClosed) {
		t.Errorf("got %v", err)
	}
	if err := <-w.ended; err == nil || !strings.Contains(err.Error(), "a mistake") {
		t.Errorf("got %v", err)
	}
	if err := p.end(); err == nil || err.Error() != protocol.LobbyClosed {
		t.Errorf("the guest gets %v", err)
	}
	if w.lobby.Alive() {
		t.Error("the lobby is alive")
	}
}

func TestSlowGuestDoesNotHoldOthers(t *testing.T) {
	t.Parallel()
	w := newWorld(t, Config{})
	owner := w.come("owner")
	slow := newConnection("")
	var g *guest
	w.lobby.do(func() { g, _ = w.lobby.arrive(protocol.Hello{Nick: "slow"}, slow) })
	flooded := make(chan error, 1)
	go func() {
		flooded <- w.lobby.do(func() {
			for range 2 * sendQueue {
				g.tell(&protocol.Room{})
			}
		})
	}()
	select {
	case <-flooded:
	case <-time.After(5 * time.Second):
		t.Fatal("the lobby waits for a slow guest")
	}
	select {
	case <-slow.quit:
	default:
		t.Error("a slow guest stays")
	}
	owner.create(protocol.RoomSettings{})
}

func TestOrdersComeInTurn(t *testing.T) {
	t.Parallel()
	w := newWorld(t, Config{})
	p := w.come("a")
	begin := time.Now()
	for range orderFreely + 5 {
		p.order(protocol.Order{Action: protocol.ActReady})
		p.notice(protocol.RoomGone)
	}
	if d := time.Since(begin); d < 4*orderPause {
		t.Errorf("many orders took %v", d)
	}
}

func TestMarksDiffer(t *testing.T) {
	t.Parallel()
	w := newWorld(t, Config{Rooms: 4})
	var marks []uint32
	for range 40 {
		marks = append(marks, w.come("same").me.Guest)
	}
	slices.Sort(marks)
	if len(slices.Compact(marks)) != 40 || marks[0] == 0 {
		t.Errorf("marks %v", marks)
	}
}

func TestRoomIsFreeWhenPlayersReturn(t *testing.T) {
	t.Parallel()
	w := newWorld(t, Config{})
	owner := w.come("owner")
	for _, failure := range []error{nil, errors.New("broken")} {
		owner.order(protocol.Order{Action: protocol.ActLeave})
		owner.create(protocol.RoomSettings{})
		owner.order(protocol.Order{Action: protocol.ActStart})
		until(owner, "game", anyWelcome)
		m := w.match()
		m.ended.Store(true)
		m.seat(protocol.Marked("owner", owner.me.Guest)).finish("")
		time.Sleep(100 * time.Millisecond)
		m.end <- failure
		playing := true
		for outside := false; !outside; {
			switch m := until(owner, "the end", func(protocol.Message) bool { return true }).(type) {
			case *protocol.Room:
				playing = m.Playing
			case *protocol.Outside:
				outside = true
			}
		}
		if playing {
			t.Error("the player is outside, but the room still plays")
		}
	}
	owner.notice(protocol.GameFailed)
}

func TestLeavingAtTheEndOfTheGame(t *testing.T) {
	t.Parallel()
	w := newWorld(t, Config{})
	owner := w.come("owner")
	owner.create(protocol.RoomSettings{})
	owner.order(protocol.Order{Action: protocol.ActStart})
	until(owner, "game", anyWelcome)
	m := w.match()
	m.ended.Store(true)
	m.seat(protocol.Marked("owner", owner.me.Guest)).finish("")
	time.Sleep(100 * time.Millisecond)
	owner.order(protocol.Order{Action: protocol.ActLeave})
	until(owner, "the end", func(*protocol.Outside) bool { return true })
	until(owner, "no room", func(r *protocol.Room) bool { return r.ID == 0 })
}

func TestHealthOfAGameThatHangsAtTheStart(t *testing.T) {
	t.Parallel()
	for name, leave := range map[string]bool{"in the room": false, "after the room": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t, Config{Start: func(Game) (Match, error) {
				<-t.Context().Done()
				return nil, t.Context().Err()
			}})
			owner := w.come("owner")
			owner.create(protocol.RoomSettings{})
			owner.order(protocol.Order{Action: protocol.ActStart})
			if leave {
				owner.order(protocol.Order{Action: protocol.ActLeave})
			}
			for start := time.Now(); w.lobby.Alive(); time.Sleep(50 * time.Millisecond) {
				if time.Since(start) > 3*stalledAfter {
					t.Fatal("a game that never starts is not noticed")
				}
			}
		})
	}
}

func TestNewNameOfTheOwnerIsListed(t *testing.T) {
	t.Parallel()
	w := newWorld(t, Config{})
	owner, other := w.come("owner"), w.come("other")
	owner.create(protocol.RoomSettings{})
	named := func(nick string) func(*protocol.Rooms) bool {
		return func(r *protocol.Rooms) bool {
			return len(r.Rooms) == 1 && r.Rooms[0].Owner == protocol.Marked(nick, owner.me.Guest)
		}
	}
	until(other, "room", named("owner"))
	owner.line.in <- &protocol.Profile{Nick: "new"}
	until(other, "new name", named("new"))
}

func TestForgottenGuestStaysOut(t *testing.T) {
	t.Parallel()
	w := newWorld(t, Config{})
	line := newConnection("")
	var guests, rooms int
	w.lobby.do(func() {
		g, _ := w.lobby.arrive(protocol.Hello{Nick: "late"}, line)
		w.lobby.forget(g)
		w.lobby.take(g, line, &protocol.Order{Action: protocol.ActCreate})
		w.lobby.take(g, line, &protocol.Order{Action: protocol.ActQuick})
		guests, rooms = len(w.lobby.guests), len(w.lobby.rooms)
	})
	if guests != 0 || rooms != 0 {
		t.Errorf("%d guests, %d rooms", guests, rooms)
	}
}

func TestQuickGameFindsPeople(t *testing.T) {
	t.Parallel()
	w := newWorld(t, Config{Rooms: 1})
	first := w.come("first")
	first.create(protocol.RoomSettings{})
	second, third := w.come("second"), w.come("third")
	second.order(protocol.Order{Action: protocol.ActCreate})
	second.notice(protocol.NoRooms)
	second.order(protocol.Order{Action: protocol.ActQuick})
	until(second, "game", anyWelcome)
	m := w.match()
	if !m.game.Quick || m.game.Settings.Heavy {
		t.Errorf("game %+v", m.game)
	}
	third.order(protocol.Order{Action: protocol.ActQuick})
	until(third, "game", anyWelcome)
	first.order(protocol.Order{Action: protocol.ActLeave})
	w.come("fourth").create(protocol.RoomSettings{})
	third.order(protocol.Order{Action: protocol.ActRemove, Target: second.me.Guest})
	third.notice(protocol.NotNow)
	m.end <- errors.New("broken")
	for _, p := range []*person{second, third} {
		p.notice(protocol.GameFailed)
	}
	if len(w.matches) != 0 {
		t.Error("there are two quick games for two players")
	}
}

func TestPlacesOfAnAddress(t *testing.T) {
	t.Parallel()
	const address = "192.0.2.1/32"
	w := newWorld(t, Config{PerAddress: 4, Rooms: 5})
	var people []*person
	for _, nick := range []string{"a", "b", "c", "d"} {
		people = append(people, w.comeFrom(address, nick, [16]byte{}))
	}
	if err := w.dial(address, protocol.Hello{Nick: "e"}).end(); err == nil || err.Error() != protocol.Crowded {
		t.Errorf("one more guest: %v", err)
	}
	for _, p := range people[:3] {
		p.create(protocol.RoomSettings{})
	}
	people[3].order(protocol.Order{Action: protocol.ActCreate})
	people[3].notice(protocol.NoRooms)
	people[2].create(protocol.RoomSettings{})
	w.comeFrom("192.0.2.2/32", "other", [16]byte{}).create(protocol.RoomSettings{})
	last := w.comeFrom("192.0.2.3/32", "last", [16]byte{})
	last.create(protocol.RoomSettings{})

	people[0].close()
	if again := w.comeFrom(address, "a", [16]byte{}); again.me.Guest == people[0].me.Guest {
		t.Error("a new guest has the place of the old one")
	}
}

func TestSleepingOwner(t *testing.T) {
	t.Parallel()
	w := newWorld(t, Config{Idle: 2 * time.Second})
	owner, member, reader := w.come("owner"), w.come("member"), w.come("reader")
	room := owner.create(protocol.RoomSettings{})
	member.join(room.ID)
	for range 5 {
		time.Sleep(600 * time.Millisecond)
		owner.order(protocol.Order{Action: protocol.ActHere})
	}
	if wake := until(owner, "a warning", func(*protocol.Wake) bool { return true }); wake.Seconds != 1 {
		t.Errorf("%d seconds are left", wake.Seconds)
	}
	owner.notice(protocol.Idle)
	r := until(member, "own room", func(r *protocol.Room) bool { return r.Owner == member.me.Guest })
	if len(r.Members) != 1 {
		t.Errorf("members %+v", r.Members)
	}
	member.notice(protocol.Idle)
	until(reader, "no rooms", func(r *protocol.Rooms) bool { return len(r.Rooms) == 0 && r.Online == 3 })
	owner.create(protocol.RoomSettings{})
	owner.order(protocol.Order{Action: protocol.ActStart})
	until(owner, "game", anyWelcome)
	m := w.match()
	time.Sleep(3 * time.Second)
	m.seat(protocol.Marked("owner", owner.me.Guest)).finish(protocol.Idle)
	until(owner, "reason", func(o *protocol.Outside) bool { return o.Reason == protocol.Idle })
}

func TestHowManyMustBeReady(t *testing.T) {
	t.Parallel()
	for players, want := range []int{0, 1, 2, 2, 2, 3, 3, 4, 4, 5} {
		if got := protocol.ReadyNeeded(players); got != want {
			t.Errorf("%d of %d players must be ready, want %d", got, players, want)
		}
	}
	w := newWorld(t, Config{})
	owner := w.come("owner")
	room := owner.create(protocol.RoomSettings{Seats: 8})
	owner.order(protocol.Order{Action: protocol.ActStart})
	until(owner, "game", anyWelcome)
	w.match().end <- nil
	until(owner, "end", func(*protocol.Outside) bool { return true })
	a, b, gone, lost := w.come("a"), w.come("b"), w.come("gone"), w.come("lost")
	a.join(room.ID)
	owner.order(protocol.Order{Action: protocol.ActStart})
	owner.notice(protocol.NotReady)
	b.join(room.ID)
	gone.join(room.ID)
	lost.join(room.ID)
	gone.close()
	lost.close()
	a.order(protocol.Order{Action: protocol.ActReady, On: true})
	until(owner, "readiness", func(r *protocol.Room) bool {
		return len(r.Members) == 5 && r.Members[1].Ready && r.Members[3].Away && r.Members[4].Away
	})
	owner.order(protocol.Order{Action: protocol.ActStart})
	until(owner, "game", anyWelcome)
	until(a, "game", anyWelcome)
	m := w.match()
	time.Sleep(200 * time.Millisecond)
	if m.seat(protocol.Marked("b", b.me.Guest)) != nil {
		t.Error("a player who is not ready is in the game")
	}
	back := w.comeFrom("", "gone", gone.me.Token)
	time.Sleep(200 * time.Millisecond)
	if m.seat(protocol.Marked("gone", back.me.Guest)) != nil {
		t.Error("a player who was away is in the game")
	}
	b.order(protocol.Order{Action: protocol.ActEnter})
	until(b, "game", anyWelcome)
}

func TestRoomWithAPassword(t *testing.T) {
	t.Parallel()
	w := newWorld(t, Config{})
	owner, guest, friend := w.come("owner"), w.comeFrom("192.0.2.1/32", "guest", [16]byte{}), w.come("friend")
	room := owner.create(protocol.RoomSettings{Seats: 8})
	owner.order(protocol.Order{Action: protocol.ActLock, Password: " secret\n"})
	until(owner, "lock", func(r *protocol.Room) bool { return r.Locked })
	until(guest, "lock in the list", func(r *protocol.Rooms) bool { return len(r.Rooms) == 1 && r.Rooms[0].Locked })
	try := func(p *person, password string) {
		p.order(protocol.Order{Action: protocol.ActJoin, Target: room.ID, Password: password})
	}
	for range freeTries {
		try(guest, "Secret")
		guest.notice(protocol.RoomLocked)
	}
	try(guest, "secret")
	guest.notice(protocol.TooManyTries)
	twin := w.comeFrom("192.0.2.1/32", "twin", [16]byte{})
	try(twin, "secret")
	twin.notice(protocol.TooManyTries)
	try(friend, "secret")
	until(friend, "room", func(r *protocol.Room) bool { return r.ID == room.ID })
	friend.close()
	until(w.comeFrom("", "friend", friend.me.Token), "the same room", func(r *protocol.Room) bool { return r.ID == room.ID })
	owner.order(protocol.Order{Action: protocol.ActLock})
	until(owner, "open room", func(r *protocol.Room) bool { return !r.Locked })
	try(guest, "")
	until(guest, "room", func(r *protocol.Room) bool { return r.ID == room.ID })
}

func TestTriesComeBack(t *testing.T) {
	t.Parallel()
	l, r, now := New(Config{}), &room{password: "x"}, time.Now()
	wrong := func(at time.Time) (n int) {
		for ; l.unlock(r, "a", "y", at).Error() == protocol.RoomLocked; n++ {
		}
		return n
	}
	if got := wrong(now); got != freeTries {
		t.Errorf("%d tries", got)
	}
	if got := wrong(now.Add(2 * tryPause)); got != 2 {
		t.Errorf("%d tries after two pauses", got)
	}
	if got := wrong(now.Add(time.Hour)); got != freeTries {
		t.Errorf("%d tries after an hour", got)
	}
	l.step(now.Add(2 * time.Hour))
	if len(l.tries) != 0 {
		t.Error("old tries are kept")
	}
}

func TestTriesOfManyAddressesAreLimited(t *testing.T) {
	t.Parallel()
	l, r, now := New(Config{}), &room{password: "x"}, time.Now()
	for range freeTries {
		l.unlock(r, "guesser", "y", now)
	}
	for i := range 2 * maxTried {
		l.unlock(r, fmt.Sprint(i), "y", now.Add(time.Duration(i)))
	}
	if len(l.tries) > maxTried {
		t.Errorf("%d addresses are kept", len(l.tries))
	}
	if err := l.unlock(r, "guesser", "x", now); err == nil || err.Error() != protocol.TooManyTries {
		t.Errorf("the guesser gets new tries: %v", err)
	}
}

func TestTeamsOfARoom(t *testing.T) {
	t.Parallel()
	w := newWorld(t, Config{})
	owner, member := w.come("owner"), w.come("member")
	room := owner.create(protocol.RoomSettings{Seats: 4})
	member.join(room.ID)
	until(owner, "member", func(r *protocol.Room) bool { return len(r.Members) == 2 })
	member.order(protocol.Order{Action: protocol.ActTeam, Target: 2})
	if r := until(owner, "answer", func(*protocol.Room) bool { return true }); r.Members[1].Team != 0 {
		t.Errorf("team %d without teams", r.Members[1].Team)
	}
	owner.order(protocol.Order{Action: protocol.ActChange, Settings: protocol.RoomSettings{Seats: 4, Teams: 2}})
	teams := func(want ...uint8) func(*protocol.Room) bool {
		return func(r *protocol.Room) bool {
			var got []uint8
			for _, m := range r.Members {
				got = append(got, m.Team)
			}
			return r.Settings.Teams > 0 && slices.Equal(got, want)
		}
	}
	until(owner, "two teams", teams(1, 2))
	member.order(protocol.Order{Action: protocol.ActTeam, Target: 3})
	if r := until(owner, "answer", func(*protocol.Room) bool { return true }); r.Members[1].Team != 2 {
		t.Errorf("team %d of 2", r.Members[1].Team)
	}
	member.order(protocol.Order{Action: protocol.ActTeam, Target: 1})
	until(owner, "one team", teams(1, 1))
	member.order(protocol.Order{Action: protocol.ActReady, On: true})
	member.order(protocol.Order{Action: protocol.ActTeam, Target: 2})
	if r := until(owner, "another team", teams(1, 2)); !r.Members[1].Ready {
		t.Error("another team makes a player not ready")
	}
	member.order(protocol.Order{Action: protocol.ActTeam, Target: 1})
	until(owner, "one team again", teams(1, 1))
	w.come("late").join(room.ID)
	until(owner, "a place in the smallest team", teams(1, 1, 2))
	owner.order(protocol.Order{Action: protocol.ActChange, Settings: protocol.RoomSettings{Seats: 4}})
	until(owner, "no teams", func(r *protocol.Room) bool {
		return r.Settings.Teams == 0 && !slices.ContainsFunc(r.Members, func(m protocol.Member) bool { return m.Team != 0 })
	})
}

func TestRemovedFromTheGame(t *testing.T) {
	t.Parallel()
	w := newWorld(t, Config{})
	owner, member := w.come("owner"), w.come("member")
	room := owner.create(protocol.RoomSettings{})
	member.join(room.ID)
	member.order(protocol.Order{Action: protocol.ActReady, On: true})
	until(owner, "readiness", func(r *protocol.Room) bool { return len(r.Members) == 2 && r.Members[1].Ready })
	owner.order(protocol.Order{Action: protocol.ActStart})
	until(member, "game", anyWelcome)
	member.order(protocol.Order{Action: protocol.ActRemove, Target: owner.me.Guest})
	member.notice(protocol.NotOwner)
	owner.order(protocol.Order{Action: protocol.ActRemove, Target: member.me.Guest})
	member.notice(protocol.Removed)
	until(member, "the end", func(*protocol.Outside) bool { return true })
	member.order(protocol.Order{Action: protocol.ActJoin, Target: room.ID})
	member.notice(protocol.Removed)
}

func TestResetRoom(t *testing.T) {
	t.Parallel()
	w := newWorld(t, Config{})
	owner, member, removed := w.come("owner"), w.come("member"), w.come("removed")
	room := owner.create(protocol.RoomSettings{Map: 2, Seats: 5, Teams: 3, Night: true})
	member.join(room.ID)
	removed.join(room.ID)
	owner.order(protocol.Order{Action: protocol.ActRemove, Target: removed.me.Guest})
	owner.order(protocol.Order{Action: protocol.ActLock, Password: "x"})
	member.order(protocol.Order{Action: protocol.ActReady, On: true})
	until(member, "lock", func(r *protocol.Room) bool { return r.Locked && r.Members[1].Ready })
	owner.order(protocol.Order{Action: protocol.ActLeave})
	until(member, "own room", func(r *protocol.Room) bool { return r.Owner == member.me.Guest && r.Locked })
	member.order(protocol.Order{Action: protocol.ActReset, Settings: protocol.RoomSettings{Map: 1, Seats: 6, Frags: 5}})
	r := until(member, "reset", func(r *protocol.Room) bool { return !r.Locked })
	if want := (protocol.RoomSettings{Map: 1, Seats: 6, Frags: 5}); r.Settings != want || r.Members[0].Ready || r.Members[0].Team != 0 {
		t.Errorf("room %+v", r)
	}
	removed.join(room.ID)
}

func TestOrderOfRooms(t *testing.T) {
	t.Parallel()
	w := newWorld(t, Config{Rooms: 5})
	a, b, c := w.come("a"), w.come("b"), w.come("c")
	small, large, full := a.create(protocol.RoomSettings{Seats: 9}), b.create(protocol.RoomSettings{Seats: 4}), c.create(protocol.RoomSettings{Seats: 2})
	for _, id := range []uint32{full.ID, large.ID, large.ID} {
		w.come("x").join(id)
	}
	until(w.come("reader"), "the order", func(r *protocol.Rooms) bool {
		return len(r.Rooms) == 3 && r.Rooms[0].ID == large.ID && r.Rooms[1].ID == small.ID && r.Rooms[2].ID == full.ID
	})
}

func TestEcho(t *testing.T) {
	t.Parallel()
	p := newWorld(t, Config{}).come("a")
	p.line.in <- &protocol.Echo{Seq: 9}
	until(p, "echo", func(e *protocol.Echo) bool { return e.Seq == 9 })
}
