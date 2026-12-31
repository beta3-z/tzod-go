package lobby

import (
	"slices"
	"strings"
	"testing"
	"time"

	"tzod/internal/protocol"
)

func must[T any](t *testing.T) func(T, error) T {
	return func(v T, err error) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
}

func (w *world) look() Overview { w.t.Helper(); return must[Overview](w.t)(w.lobby.Look()) }

func (w *world) playing(people ...*person) (uint32, *fakeMatch) {
	w.t.Helper()
	room := people[0].create(protocol.RoomSettings{Seats: 8})
	for _, p := range people[1:] {
		p.join(room.ID)
		p.order(protocol.Order{Action: protocol.ActReady, On: true})
	}
	if len(people) > 1 {
		until(people[0], "readiness", func(r *protocol.Room) bool {
			return len(r.Members) == len(people) && !slices.ContainsFunc(r.Members[1:], func(m protocol.Member) bool { return !m.Ready })
		})
	}
	people[0].order(protocol.Order{Action: protocol.ActStart})
	for _, p := range people {
		until(p, "game", anyWelcome)
	}
	return room.ID, w.match()
}

func (p *person) sentOut(why string) {
	p.t.Helper()
	until(p, "no room", func(r *protocol.Room) bool { return r.ID == 0 })
	outside, told := false, why == ""
	timer := time.After(5 * time.Second)
	for !outside || !told {
		select {
		case m := <-p.line.out:
			switch m := m.(type) {
			case *protocol.Outside:
				outside = true
			case *protocol.Notice:
				told = told || m.Text == why
			case *protocol.Room:
				if m.ID != 0 {
					p.t.Errorf("%s is in a room again: %+v", p.nick, m)
				}
			}
		case <-timer:
			p.t.Fatalf("%s: outside %v, told %v", p.nick, outside, told)
		}
	}
}

func TestOwnerClosesTheRoom(t *testing.T) {
	t.Parallel()
	w := newWorld(t, Config{})
	owner, a, b, stranger := w.come("owner"), w.come("a"), w.come("b"), w.come("stranger")
	id, m := w.playing(owner, a, b)
	a.order(protocol.Order{Action: protocol.ActClose, Target: id})
	a.notice(protocol.NotOwner)
	stranger.order(protocol.Order{Action: protocol.ActClose, Target: id})
	stranger.notice(protocol.RoomGone)
	if got := w.look().Rooms; len(got) != 1 || m.ended.Load() {
		t.Fatalf("a stranger has closed the room: %+v", got)
	}
	owner.order(protocol.Order{Action: protocol.ActClose})
	owner.sentOut("")
	a.sentOut(protocol.ClosedByOwner)
	b.sentOut(protocol.ClosedByOwner)
	if got := w.look(); len(got.Rooms) != 0 || len(got.Guests) != 4 {
		t.Errorf("got %+v", got)
	}
	a.create(protocol.RoomSettings{})
}

func TestAdministratorClosesRooms(t *testing.T) {
	t.Parallel()
	w := newWorld(t, Config{})
	owner, a, other, quick := w.come("owner"), w.come("a"), w.come("other"), w.come("quick")
	id, _ := w.playing(owner, a)
	_, calm := w.playing(other)
	quick.order(protocol.Order{Action: protocol.ActQuick})
	until(quick, "quick game", anyWelcome)
	fast := w.match()
	if found := must[bool](t)(w.lobby.CloseRoom(id)); !found {
		t.Error("the room is not found")
	}
	owner.sentOut(protocol.ClosedByAdmin)
	a.sentOut(protocol.ClosedByAdmin)
	if must[bool](t)(w.lobby.CloseRoom(id)) {
		t.Error("the room is closed twice")
	}
	rooms := w.look().Rooms
	if len(rooms) != 2 || calm.ended.Load() {
		t.Fatalf("other rooms are closed too: %+v", rooms)
	}
	i := slices.IndexFunc(rooms, func(r RoomView) bool { return r.Quick })
	if !must[bool](t)(w.lobby.CloseRoom(rooms[i].ID)) {
		t.Error("the quick game is not found")
	}
	quick.sentOut(protocol.ClosedByAdmin)
	for !fast.ended.Load() {
		time.Sleep(time.Millisecond)
	}
	quick.order(protocol.Order{Action: protocol.ActQuick})
	until(quick, "another quick game", anyWelcome)
}

func TestRoomClosedByTheAdministratorBeforeItsGameStarts(t *testing.T) {
	t.Parallel()
	starts, made := make(chan struct{}), &fakeMatch{end: make(chan error, 1), seats: map[string]*fakeSeat{}}
	w := newWorld(t, Config{Start: func(Game) (Match, error) { <-starts; return made, nil }})
	owner := w.come("owner")
	room := owner.create(protocol.RoomSettings{})
	owner.order(protocol.Order{Action: protocol.ActStart})
	until(owner, "start", func(r *protocol.Room) bool { return r.Playing })
	must[bool](t)(w.lobby.CloseRoom(room.ID))
	until(owner, "no room", func(r *protocol.Room) bool { return r.ID == 0 })
	close(starts)
	for !made.ended.Load() {
		time.Sleep(time.Millisecond)
	}
	if made.seat(protocol.Marked("owner", owner.me.Guest)) != nil {
		t.Error("the owner is in the game of a closed room")
	}
}

func TestNumberOfRoomsChanges(t *testing.T) {
	t.Parallel()
	w := newWorld(t, Config{Rooms: 3})
	var people []*person
	for i := range 3 {
		p := w.come(string(rune('a' + i)))
		p.create(protocol.RoomSettings{})
		people = append(people, p)
	}
	late := w.come("late")
	refused := func(p *person) {
		t.Helper()
		p.order(protocol.Order{Action: protocol.ActCreate})
		p.notice(protocol.NoRooms)
	}
	refused(late)
	w.lobby.LimitRooms(4)
	late.create(protocol.RoomSettings{})
	late.order(protocol.Order{Action: protocol.ActLeave})
	until(late, "leaving", func(r *protocol.Room) bool { return r.ID == 0 })
	w.lobby.LimitRooms(1)
	if got := w.look(); got.Limit != 1 || len(got.Rooms) != 3 {
		t.Fatalf("got %+v", got)
	}
	refused(late)
	refused(people[0])
	for _, p := range people[:2] {
		p.order(protocol.Order{Action: protocol.ActLeave})
		until(p, "leaving", func(r *protocol.Room) bool { return r.ID == 0 })
		refused(late)
	}
	people[2].order(protocol.Order{Action: protocol.ActLeave})
	until(people[2], "leaving", func(r *protocol.Room) bool { return r.ID == 0 })
	late.create(protocol.RoomSettings{})
	w.lobby.LimitRooms(-5)
	if got := w.look().Limit; got != 0 {
		t.Errorf("limit %d", got)
	}
}

func TestFewerRoomsDoNotPushOutPeople(t *testing.T) {
	t.Parallel()
	w := newWorld(t, Config{Rooms: 20})
	for i := range 20 {
		p := w.come(string(rune('a' + i)))
		p.create(protocol.RoomSettings{})
	}
	w.lobby.LimitRooms(0)
	most := 0
	w.lobby.do(func() { most = w.lobby.mostGuests() })
	if most < 20*MaxSeats {
		t.Errorf("only %d guests may stay", most)
	}
}

func TestNobodyNew(t *testing.T) {
	t.Parallel()
	w := newWorld(t, Config{})
	owner, friend := w.come("owner"), w.come("friend")
	w.playing(owner, friend)
	w.lobby.Shut(true)
	if !w.look().Shut {
		t.Error("the page does not know")
	}
	for _, token := range [][16]byte{{}, {1, 2, 3}} {
		if err := w.dial("", protocol.Hello{Nick: "new", Token: token}).end(); err == nil || err.Error() != protocol.NobodyNew {
			t.Errorf("got %v", err)
		}
	}
	friend.close()
	back := w.comeFrom("", "friend", friend.me.Token)
	if back.me.Guest != friend.me.Guest {
		t.Error("the friend is a new guest")
	}
	until(back, "the same game", anyWelcome)
	owner.order(protocol.Order{Action: protocol.ActLeave})
	owner.create(protocol.RoomSettings{})
	w.lobby.Shut(false)
	w.come("new")
}

func TestAdministratorRemovesAPlayer(t *testing.T) {
	t.Parallel()
	w := newWorld(t, Config{})
	owner, friend := w.come("owner"), w.come("friend")
	id, m := w.playing(owner, friend)
	if must[bool](t)(w.lobby.RemoveGuest(0)) {
		t.Error("nobody is found")
	}
	if !must[bool](t)(w.lobby.RemoveGuest(owner.me.Guest)) {
		t.Error("the player is not found")
	}
	if err := owner.end(); err == nil || err.Error() != protocol.RemovedByAdmin {
		t.Errorf("got %v", err)
	}
	until(friend, "the room", func(r *protocol.Room) bool {
		return r.ID == id && len(r.Members) == 1 && r.Owner == friend.me.Guest
	})
	if m.ended.Load() {
		t.Error("the game has ended for others")
	}
	if again := w.comeFrom("", "owner", owner.me.Token); again.me.Guest == owner.me.Guest {
		t.Error("the removed player has the old place")
	}
	friend.close()
	if !must[bool](t)(w.lobby.RemoveGuest(friend.me.Guest)) {
		t.Error("a player without a connection is not found")
	}
	if got := w.look(); len(got.Rooms) != 0 || len(got.Guests) != 1 {
		t.Errorf("got %+v", got)
	}
}

func TestAnnouncement(t *testing.T) {
	t.Parallel()
	w := newWorld(t, Config{})
	waiting, player := w.come("waiting"), w.come("player")
	w.playing(player)
	w.lobby.Announce("  Restart\x00\n in 5 minutes " + strings.Repeat("Ж", 200))
	for _, p := range []*person{waiting, player} {
		m := until(p, "announcement", func(*protocol.Announcement) bool { return true })
		if !strings.HasPrefix(m.Text, "Restart in 5 minutes Ж") || len([]rune(m.Text)) != protocol.MaxAnnouncement {
			t.Errorf("%s got %q", p.nick, m.Text)
		}
	}
}

func TestViewOfTheAdministrator(t *testing.T) {
	t.Parallel()
	w := newWorld(t, Config{Rooms: 7})
	p := &person{t: t, nick: "Near", line: &fakeLine{in: make(chan protocol.Message), out: make(chan protocol.Message, 256), address: "1.2.3.4/32", ping: 30 * time.Millisecond}, ended: make(chan error, 1)}
	go func() { p.ended <- w.lobby.Serve(t.Context(), protocol.Hello{Nick: "Near"}, p.line) }()
	p.me = until(p, "session", func(*protocol.Session) bool { return true })
	time.Sleep(20 * time.Millisecond)
	far := w.comeFrom("2001:db8::/64", "Far", [16]byte{})
	room := p.create(protocol.RoomSettings{Map: 1, Seats: 5, Bots: 2})
	far.join(room.ID)
	p.order(protocol.Order{Action: protocol.ActLock, Password: "secret"})
	until(far, "password", func(r *protocol.Room) bool { return r.Locked })
	far.close()
	got := w.look()
	if got.Limit != 7 || got.Shut || len(got.Rooms) != 1 || len(got.Guests) != 2 {
		t.Fatalf("got %+v", got)
	}
	if want := (RoomView{ID: room.ID, Owner: protocol.Marked("Near", p.me.Guest), Map: "b", Players: 2, Seats: 5, Bots: 2, Locked: true}); got.Rooms[0] != want {
		t.Errorf("room %+v", got.Rooms[0])
	}
	first, second := got.Guests[0], got.Guests[1]
	if first.Here < second.Here || first.Here > time.Minute {
		t.Errorf("time %v and %v", first.Here, second.Here)
	}
	first.Here, second.Here = 0, 0
	if want := (GuestView{ID: p.me.Guest, Name: protocol.Marked("Near", p.me.Guest), Address: "1.2.3.4/32", Room: room.ID, Ping: 30 * time.Millisecond}); first != want {
		t.Errorf("guest %+v", first)
	}
	if want := (GuestView{ID: far.me.Guest, Name: protocol.Marked("Far", far.me.Guest), Address: "2001:db8::/64", Room: room.ID, Away: true}); second != want {
		t.Errorf("guest %+v", second)
	}
}

func (p *person) stopReading(s *fakeSeat) {
	p.t.Helper()
	frame := protocol.Encode(&protocol.Echo{})
	for range 10000 {
		select {
		case s.out <- frame:
		case <-time.After(100 * time.Millisecond):
			return
		}
	}
	p.t.Fatal("the line never fills")
}

func (s *fakeSeat) left(t *testing.T) {
	t.Helper()
	timer := time.After(2 * time.Second)
	for {
		select {
		case _, open := <-s.out:
			if !open {
				return
			}
		case <-timer:
			t.Fatal("the player still drives")
		}
	}
}

func TestSlowPlayerLosesTheTankAtOnce(t *testing.T) {
	t.Parallel()
	for name, end := range map[string]func(w *world, owner, slow *person){
		"administrator": func(w *world, _, slow *person) { must[bool](w.t)(w.lobby.RemoveGuest(slow.me.Guest)) },
		"owner": func(_ *world, owner, slow *person) {
			owner.order(protocol.Order{Action: protocol.ActRemove, Target: slow.me.Guest})
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t, Config{})
			owner, slow := w.come("owner"), w.come("slow")
			_, m := w.playing(owner, slow)
			seat := m.seat(protocol.Marked("slow", slow.me.Guest))
			slow.stopReading(seat)
			end(w, owner, slow)
			seat.left(t)
			if m.ended.Load() {
				t.Error("the game has ended for others")
			}
		})
	}
}

func TestSlowPlayerReturnsToTheSameGame(t *testing.T) {
	t.Parallel()
	w := newWorld(t, Config{})
	first, slow := w.come("first"), w.come("slow")
	first.order(protocol.Order{Action: protocol.ActQuick})
	until(first, "game", anyWelcome)
	m := w.match()
	slow.order(protocol.Order{Action: protocol.ActQuick})
	until(slow, "game", anyWelcome)
	nick := protocol.Marked("slow", slow.me.Guest)
	seat := m.seat(nick)
	slow.stopReading(seat)
	slow.order(protocol.Order{Action: protocol.ActLeave})
	slow.order(protocol.Order{Action: protocol.ActQuick})
	slow.order(protocol.Order{Action: protocol.ActHere})
	w.look()
	until(slow, "the end of the old visit", func(*protocol.Outside) bool { return true })
	until(slow, "the same game", anyWelcome)
	if again := m.seat(nick); again == seat || len(w.matches) != 0 {
		t.Error("the player has the old seat or another game")
	}
}
