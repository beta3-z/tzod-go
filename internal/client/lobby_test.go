package client

import (
	"context"
	"log/slog"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/hajimehoshi/ebiten/v2"

	"tzod/internal/lobby"
	"tzod/internal/netclient"
	"tzod/internal/protocol"
	"tzod/internal/server"
	"tzod/internal/sim"
)

type roomMatch struct{ *server.Match }

func (m roomMatch) Join(ctx context.Context, hello protocol.Hello, may func() bool) (lobby.Seat, error) {
	s, err := m.Sit(ctx, hello, may)
	if err != nil {
		return nil, err
	}
	return s, nil
}

func serveRooms(t *testing.T, idle time.Duration) (string, *trackingListener) {
	t.Helper()
	files := []server.MapFile{{Name: "arena", Data: arena(t, "a")}, {Name: "../dm1", Data: arena(t, "b")}}
	l := lobby.New(lobby.Config{Maps: []string{"arena", "../dm1"}, Rooms: 3, Start: func(g lobby.Game) (lobby.Match, error) {
		m, err := server.NewMatch(server.Config{
			Maps: files[g.Settings.Map : g.Settings.Map+1], MaxPlayers: 8, Bots: int(g.Settings.Bots), OneRound: !g.Quick,
			FragLimit: int(g.Settings.Frags), IdleLimit: idle, Break: 100 * time.Millisecond,
		})
		return roomMatch{m}, err
	}})
	go l.Run(t.Context())
	srv := httptest.NewUnstartedServer(server.NewEntrance(server.Access{}).Open(nil, slog.New(slog.DiscardHandler), func(ctx context.Context, h protocol.Hello, line *server.Line) error {
		return l.Serve(ctx, h, line)
	}))
	conns := &trackingListener{Listener: srv.Listener}
	srv.Listener = conns
	srv.Start()
	t.Cleanup(srv.Close)
	return "ws" + strings.TrimPrefix(srv.URL, "http") + "/ws", conns
}

func (v *visitor) play(what string, ok func() bool) {
	v.t.Helper()
	v.wait(what, func() bool {
		v.a.ticks++
		v.a.stepLobby()
		v.press()
		return ok()
	})
}

const (
	quickX, quickY     = 800, 100
	newRoomX, newRoomY = 800, 150
	firstX, firstY     = 200, 110
	actionX            = 500
	actionY            = viewHeight - 60
	closeX, closeY     = 512, viewHeight/2 + 34
)

func TestOnlineGame(t *testing.T) {
	v := newVisitor(t)
	a := v.a
	address, conns := serveRooms(t, 0)
	a.join(address)
	v.play("lobby", func() bool { return a.lobby != nil && a.lobby.online == 1 })
	v.click(newRoomX, newRoomY)
	v.play("own room", func() bool { return a.lobby.room != nil })
	if r := a.lobby.room; r.Owner != a.lobby.me || r.Settings.Frags != uint16(a.set.Frags) {
		t.Errorf("room %+v", r)
	}
	a.lobby.draft.Frags = 0
	a.lobby.draft.Minutes = 7
	v.play("new settings", func() bool { return a.lobby.room.Settings.Minutes == 7 })
	a.set.Nick = "Newname"
	v.play("new name", func() bool { return a.lobby.room.Members[0].Nick == "Newname" })

	friend, err := lobbyGuest(t, address)
	if err != nil {
		t.Fatal(err)
	}
	friend(&protocol.Order{Action: protocol.ActJoin, Target: a.lobby.room.ID})
	v.play("a friend", func() bool { return len(a.lobby.room.Members) == 2 })
	v.click(actionX, actionY)
	friend(&protocol.Order{Action: protocol.ActReady, On: true})
	v.play("readiness", func() bool { return a.lobby.room.Members[1].Ready })
	if a.game != nil {
		t.Fatal("the game starts without a friend")
	}
	v.click(actionX, actionY)
	v.play("game", func() bool { return a.game != nil && a.menu == nil })
	if a.game.welcome.Map != "arena" || !a.game.lastRound {
		t.Errorf("map %q, the last round: %v", a.game.welcome.Map, a.game.lastRound)
	}

	me, room, before := a.lobby.me, a.lobby.room.ID, a.game
	conns.dropAll()
	v.play("the same game again", func() bool {
		return a.game != nil && a.game != before && a.lobby.room != nil && a.retries == 0 && a.menu == nil
	})
	if a.lobby.me != me || a.lobby.room.ID != room {
		t.Error("the player is somebody else after a lost connection")
	}

	a.open((*shell).pausePage)
	v.press()
	v.press(ebiten.KeyArrowDown)
	for range 4 {
		v.press(ebiten.KeyArrowDown)
	}
	v.press(ebiten.KeyEnter)
	v.play("lobby again", func() bool { return a.game == nil && a.lobby != nil && a.lobby.room == nil })
	v.click(quickX, quickY)
	v.play("quick game", func() bool { return a.game != nil && !a.game.lastRound })
	a.leave("")
	if a.lobby != nil || a.menu == nil {
		t.Error("the lobby stays")
	}
}

func lobbyGuest(t *testing.T, address string) (func(protocol.Message), error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	t.Cleanup(cancel)
	c, err := netclient.Dial(ctx, address, "", protocol.Hello{Nick: "friend"})
	if err != nil {
		return nil, err
	}
	go func() {
		for {
			if _, err := c.Read(ctx); err != nil {
				return
			}
		}
	}()
	return func(m protocol.Message) { c.Send(ctx, m) }, nil
}

func TestIdlePlayerComesToTheLobby(t *testing.T) {
	v := newVisitor(t)
	a := v.a
	address, _ := serveRooms(t, time.Second)
	a.join(address)
	v.play("lobby", func() bool { return a.lobby != nil })
	v.click(quickX, quickY)
	v.play("game", func() bool { return a.game != nil })
	v.play("the end", func() bool { return a.game == nil })
	if a.lobby == nil || a.lobby.notice != protocol.Idle {
		t.Fatalf("lobby %+v, notice %q", a.lobby, a.notice)
	}
}

func TestOrdersOfThePages(t *testing.T) {
	v := newVisitor(t)
	a := v.a
	out := make(chan protocol.Message, 64)
	a.link = &link{out: out}
	order := func(want protocol.Order) {
		t.Helper()
		select {
		case m := <-out:
			if o, ok := m.(*protocol.Order); !ok || *o != want {
				t.Errorf("got %+v, want %+v", m, want)
			}
		default:
			t.Errorf("nothing is sent, want %+v", want)
		}
	}
	tell := func(m protocol.Message) {
		t.Helper()
		if err := a.message(m); err != nil {
			t.Fatal(err)
		}
		v.press()
	}
	tell(&protocol.Session{Guest: 5, Maps: a.assets.maps})
	tell(&protocol.Rooms{Rooms: []protocol.RoomInfo{{ID: 77, Owner: "x", Seats: 2}}})
	v.click(firstX, firstY)
	order(protocol.Order{Action: protocol.ActJoin, Target: 77})
	room := protocol.Room{ID: 77, Owner: 6, Settings: protocol.RoomSettings{Seats: 4}, Members: []protocol.Member{{ID: 6, Nick: "x"}, {ID: 5, Nick: "me"}}}
	tell(&room)
	v.click(actionX, actionY)
	order(protocol.Order{Action: protocol.ActReady, On: true})
	v.click(800, 150)
	if a.lobby.choosing {
		t.Error("a member chooses the map")
	}
	owned := room
	owned.Owner = 5
	tell(&owned)
	v.click(800, 150)
	if !a.lobby.choosing {
		t.Fatal("the owner cannot choose the map")
	}
	v.press()
	v.press(ebiten.KeyPageDown)
	v.click(100, 160)
	if a.lobby.choosing || a.lobby.draft.Map == 0 {
		t.Errorf("map %d is chosen", a.lobby.draft.Map)
	}
	v.press(ebiten.KeyEscape)
	order(protocol.Order{Action: protocol.ActLeave})
}

func TestHostileLobby(t *testing.T) {
	v := newVisitor(t)
	a := v.a
	a.link = &link{out: make(chan protocol.Message, 1024)}
	refuse := func(m protocol.Message) {
		t.Helper()
		if err := a.message(m); err == nil {
			t.Errorf("%T is accepted", m)
		}
	}
	for _, m := range []protocol.Message{&protocol.Rooms{}, &protocol.Room{}, &protocol.Outside{}, &protocol.Notice{}, &protocol.Wake{}, &protocol.Echo{}, &protocol.Announcement{}} {
		refuse(m)
	}
	refuse(&protocol.Session{})
	refuse(&protocol.Session{Maps: make([]string, mostMaps+1)})
	accept := func(m protocol.Message) {
		t.Helper()
		if err := a.message(m); err != nil {
			t.Fatalf("%T: %v", m, err)
		}
		for range 3 {
			v.press()
			a.ticks += sim.TickRate
			a.stepLobby()
		}
	}
	long := strings.Repeat("\x00Ж\n", 80)
	accept(&protocol.Session{Guest: 1, Maps: []string{"", "../../secret", long}})
	refuse(&protocol.Rooms{Rooms: make([]protocol.RoomInfo, mostRooms+1)})
	refuse(&protocol.Room{ID: 1, Members: make([]protocol.Member, mostMembers+1)})
	for _, m := range []protocol.Message{&protocol.Snapshot{}, &protocol.Players{}, &protocol.Map{Packed: []byte("x")}, &protocol.Chat{Text: long}, &protocol.RoundEnd{}} {
		accept(m)
	}
	accept(&protocol.Rooms{Online: 65535, Rooms: []protocol.RoomInfo{{ID: 1, Owner: long, Map: 65535, Players: 255, Seats: 0, Bots: 255}, {Quick: true, Playing: true}}})
	accept(&protocol.Notice{Text: long})
	accept(&protocol.Announcement{Text: long})
	v.a.Draw(v.screen)
	accept(&protocol.Wake{Seconds: 65535})
	accept(&protocol.Echo{Seq: 1})
	wild := protocol.RoomSettings{Map: 65535, Seats: 255, Bots: 255, Difficulty: 255, Teams: 255, Frags: 65535, Minutes: 65535}
	for _, owner := range []uint32{1, 2, 0} {
		for _, playing := range []bool{false, true} {
			accept(&protocol.Room{ID: 9, Owner: owner, Playing: playing, Settings: wild, Members: []protocol.Member{{ID: 1, Nick: long, Skin: long, Team: 255}, {ID: 1}}})
			accept(&protocol.Room{ID: 9, Owner: owner, Playing: playing})
			accept(&protocol.Room{ID: 9, Owner: owner, Playing: playing, Members: make([]protocol.Member, mostMembers)})
		}
	}
	accept(&protocol.Outside{Reason: long})
	accept(&protocol.Room{})
}

func TestTokenIsForItsServerOnly(t *testing.T) {
	a := &app{assets: silent(), set: defaultSettings(), pass: pass{"one", [16]byte{1}}}
	for server, want := range map[string][16]byte{"one": {1}, "two": {}, "": {}} {
		if a.server = server; a.hello().Token != want {
			t.Errorf("%q gets %v", server, a.hello().Token)
		}
	}
}

func TestSettingsAreForThisGame(t *testing.T) {
	a := &app{assets: silent(), set: defaultSettings()}
	out := make(chan protocol.Message, 64)
	a.link = &link{out: out}
	tell := func(m protocol.Message) {
		t.Helper()
		if err := a.message(m); err != nil {
			t.Fatal(err)
		}
	}
	steps := func() (orders int) {
		for range sim.TickRate {
			a.ticks++
			a.stepLobby()
		}
		for len(out) > 0 {
			if _, ok := (<-out).(*protocol.Order); ok {
				orders++
			}
		}
		return orders
	}
	room := protocol.Room{ID: 1, Owner: 5, Settings: protocol.RoomSettings{Seats: 4}, Members: []protocol.Member{{ID: 5}}}
	changed := func(change func(*protocol.Room)) *protocol.Room {
		r := room
		change(&r)
		return &r
	}
	for what, other := range map[string]*protocol.Room{
		"a game":        changed(func(r *protocol.Room) { r.Playing = true }),
		"another owner": changed(func(r *protocol.Room) { r.Owner = 6 }),
	} {
		tell(&protocol.Session{Guest: 5, Maps: []string{"a"}})
		tell(&room)
		a.lobby.draft.Frags = 42
		tell(other)
		tell(&room)
		if n := steps(); n != 0 || a.lobby.draft.Frags != 0 {
			t.Errorf("after %s: %d orders, draft %+v", what, n, a.lobby.draft)
		}
	}
}

func TestStartSendsTheSettingsFirst(t *testing.T) {
	v := newVisitor(t)
	a := v.a
	out := make(chan protocol.Message, 64)
	a.link = &link{out: out}
	for _, m := range []protocol.Message{
		&protocol.Session{Guest: 5, Maps: a.assets.maps},
		&protocol.Room{ID: 1, Owner: 5, Settings: protocol.RoomSettings{Seats: 4}, Members: []protocol.Member{{ID: 5}}},
	} {
		if err := a.message(m); err != nil {
			t.Fatal(err)
		}
	}
	a.lobby.draft.Frags = 42
	v.click(actionX, actionY)
	var got []protocol.Action
	for len(out) > 0 {
		if o, ok := (<-out).(*protocol.Order); ok {
			got = append(got, o.Action)
		}
	}
	if !slices.Equal(got, []protocol.Action{protocol.ActChange, protocol.ActStart}) {
		t.Errorf("orders %v", got)
	}
}

func roomVisitor(t *testing.T) (*visitor, func(protocol.Message), func() []protocol.Order) {
	v := newVisitor(t)
	out := make(chan protocol.Message, 64)
	v.a.link = &link{out: out}
	tell := func(m protocol.Message) {
		t.Helper()
		if err := v.a.message(m); err != nil {
			t.Fatal(err)
		}
		v.press()
	}
	tell(&protocol.Session{Guest: 5, Maps: v.a.assets.maps})
	return v, tell, func() (orders []protocol.Order) {
		v.a.ticks++
		v.a.stepLobby()
		for len(out) > 0 {
			if o, ok := (<-out).(*protocol.Order); ok {
				orders = append(orders, *o)
			}
		}
		return orders
	}
}

func ownRoom(change func(*protocol.Room)) *protocol.Room {
	r := &protocol.Room{ID: 77, Owner: 5, Settings: protocol.RoomSettings{Seats: 4}, Members: []protocol.Member{{ID: 5, Nick: "me"}, {ID: 6, Nick: "x"}}}
	change(r)
	return r
}

func TestLockedRoom(t *testing.T) {
	v, tell, orders := roomVisitor(t)
	l := v.a.lobby
	tell(&protocol.Rooms{Rooms: []protocol.RoomInfo{{ID: 77, Owner: "x", Seats: 2, Locked: true}}})
	v.click(firstX, firstY)
	if got := orders(); len(got) != 0 || l.asking != 77 {
		t.Fatalf("orders %+v, asking %d", got, l.asking)
	}
	v.press()
	l.key = "secret"
	v.a.shell.focus = keyField
	v.press(ebiten.KeyEnter)
	if got := orders(); !slices.Equal(got, []protocol.Order{{Action: protocol.ActJoin, Target: 77, Password: "secret"}}) {
		t.Errorf("orders %+v", got)
	}
	tell(&protocol.Notice{Text: protocol.RoomLocked})
	if l.asking != 77 {
		t.Error("the question is closed after a wrong password")
	}
	tell(ownRoom(func(r *protocol.Room) { r.Owner, r.Locked = 6, true }))
	if l.asking != 0 || l.key != "" {
		t.Error("the password is still here")
	}
}

func TestOwnerSetsAPassword(t *testing.T) {
	v, tell, orders := roomVisitor(t)
	l := v.a.lobby
	tell(ownRoom(func(*protocol.Room) {}))
	v.a.shell.focus, l.lock = lockField, "sec"
	v.press()
	tell(ownRoom(func(r *protocol.Room) { r.Members[1].Ready = true }))
	if l.lock != "sec" {
		t.Errorf("another player has changed the password to %q", l.lock)
	}
	if got := orders(); len(got) != 0 {
		t.Errorf("orders while typing: %+v", got)
	}
	v.press(ebiten.KeyEnter)
	if got := orders(); !slices.Equal(got, []protocol.Order{{Action: protocol.ActLock, Password: "sec"}}) {
		t.Errorf("orders %+v", got)
	}
	tell(ownRoom(func(r *protocol.Room) { r.Locked = true }))
	if got := orders(); len(got) != 0 || l.lock != "sec" {
		t.Errorf("orders %+v, password %q", got, l.lock)
	}
	v.a.resetRoom()
	if got := orders(); len(got) != 1 || got[0].Action != protocol.ActReset || l.lock != "" {
		t.Errorf("orders %+v, password %q", got, l.lock)
	}
}

func TestSleepingOwnerIsWarned(t *testing.T) {
	v, tell, orders := roomVisitor(t)
	l := v.a.lobby
	tell(ownRoom(func(*protocol.Room) {}))
	orders()
	tell(&protocol.Wake{Seconds: 60})
	v.a.ticks += 2 * herePause
	v.press()
	if got := orders(); len(got) != 0 || l.wakeUntil.IsZero() {
		t.Errorf("orders of a sleeping owner: %+v", got)
	}
	v.x += 5
	v.press()
	if got := orders(); !slices.Equal(got, []protocol.Order{{Action: protocol.ActHere}}) || !l.wakeUntil.IsZero() {
		t.Errorf("orders %+v", got)
	}
	v.x += 5
	v.press()
	if got := orders(); len(got) != 0 {
		t.Errorf("orders at every move: %+v", got)
	}
	tell(&protocol.Wake{Seconds: 60})
	tell(ownRoom(func(r *protocol.Room) { r.Owner = 6 }))
	if !l.wakeUntil.IsZero() {
		t.Error("the warning stays with another owner")
	}
}

func TestOwnerRemovesDuringTheGame(t *testing.T) {
	v, tell, orders := roomVisitor(t)
	tell(ownRoom(func(r *protocol.Room) { r.Playing = true }))
	v.a.open((*shell).peoplePage)
	v.press()
	v.click(900, 120)
	if got := orders(); !slices.Equal(got, []protocol.Order{{Action: protocol.ActRemove, Target: 6}}) {
		t.Errorf("orders %+v", got)
	}
	tell(ownRoom(func(r *protocol.Room) { r.Owner = 6 }))
	if v.press(); len(orders()) != 0 {
		t.Error("another owner is not respected")
	}
}

func TestOwnerClosesTheRoom(t *testing.T) {
	v, tell, orders := roomVisitor(t)
	a := v.a
	closed := protocol.Order{Action: protocol.ActClose}
	tell(ownRoom(func(r *protocol.Room) { r.Owner = 6 }))
	a.open((*shell).closePage)
	v.press()
	v.click(closeX, closeY)
	if got := orders(); len(got) != 0 {
		t.Errorf("orders of a member: %+v", got)
	}
	for _, playing := range []bool{false, true} {
		tell(ownRoom(func(r *protocol.Room) { r.Playing = playing }))
		a.open((*shell).lobbyPage)
		v.press()
		v.click(900, 564)
		if got := orders(); len(got) != 0 {
			t.Errorf("closed without a question: %+v", got)
		}
		v.press(ebiten.KeyEscape)
		if got := orders(); len(got) != 0 {
			t.Errorf("orders after a refusal: %+v", got)
		}
		v.click(900, 564)
		v.click(closeX, closeY)
		if got := orders(); !slices.Equal(got, []protocol.Order{closed}) {
			t.Errorf("playing %v: orders %+v", playing, got)
		}
	}
}

func TestAnnouncementIsShownForSomeTime(t *testing.T) {
	v, tell, _ := roomVisitor(t)
	l := v.a.lobby
	tell(&protocol.Announcement{Text: "Restart\x00 soon"})
	if l.news != "Restart soon" {
		t.Errorf("got %q", l.news)
	}
	if got := l.newsAtTick(v.a.ticks + newsTime - 1); got != "Restart soon" {
		t.Errorf("%q is on the screen", got)
	}
	if got := l.newsAtTick(v.a.ticks + newsTime); got != "" {
		t.Errorf("%q stays for ever", got)
	}
	tell(&protocol.Notice{Text: protocol.RoomFull})
	if got := l.newsAtTick(v.a.ticks + noticeTime - 1); got != "" {
		t.Errorf("%q covers the answer of the server", got)
	}
	if got := l.newsAtTick(v.a.ticks + noticeTime); got != "Restart soon" {
		t.Errorf("%q is on the screen after the answer", got)
	}
}

func TestPingOfTheLobby(t *testing.T) {
	v, tell, _ := roomVisitor(t)
	l := v.a.lobby
	l.echoSeq, l.echoAt = 3, time.Now().Add(-120*time.Millisecond)
	tell(&protocol.Echo{Seq: 2})
	if l.ping != 0 {
		t.Error("an old answer is counted")
	}
	tell(&protocol.Echo{Seq: 3})
	if l.ping < 120 || l.ping > 1000 {
		t.Errorf("ping %d", l.ping)
	}
}

func TestPasswordOfAFormerOwnerIsForgotten(t *testing.T) {
	v, tell, orders := roomVisitor(t)
	tell(ownRoom(func(*protocol.Room) {}))
	v.a.shell.focus, v.a.lobby.lock = lockField, "sec"
	tell(ownRoom(func(r *protocol.Room) { r.Owner = 6 }))
	v.a.shell.focus = ""
	tell(ownRoom(func(*protocol.Room) {}))
	if got := orders(); len(got) != 0 || v.a.lobby.lock != "" {
		t.Errorf("orders %+v, password %q", got, v.a.lobby.lock)
	}
}
