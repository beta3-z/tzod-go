package lobby

import (
	"cmp"
	"slices"
	"time"

	"tzod/internal/protocol"
)

type Overview struct {
	Limit  int
	Shut   bool
	Rooms  []RoomView
	Guests []GuestView
}

type RoomView struct {
	ID                     uint32
	Owner, Map             string
	Players, Seats, Bots   int
	Quick, Playing, Locked bool
}

type GuestView struct {
	ID         uint32
	Name       string
	Address    string
	Room       uint32
	Ping, Here time.Duration
	Away       bool
}

func (l *Lobby) Look() (o Overview, err error) {
	err = l.do(func() {
		o = Overview{Limit: l.limit, Shut: l.shut}
		for _, r := range l.rooms {
			o.Rooms = append(o.Rooms, RoomView{
				ID: r.id, Owner: r.ownerName(), Map: l.cfg.Maps[r.settings.Map], Players: len(r.members),
				Seats: int(r.settings.Seats), Bots: int(r.settings.Bots), Quick: r.quick, Playing: r.playing, Locked: r.password != "",
			})
		}
		for _, g := range l.guests {
			o.Guests = append(o.Guests, g.view())
		}
	})
	slices.SortFunc(o.Guests, func(a, b GuestView) int { return cmp.Or(cmp.Compare(b.Here, a.Here), cmp.Compare(a.ID, b.ID)) })
	return o, err
}

func (g *guest) view() GuestView {
	v := GuestView{
		ID: g.id, Name: protocol.Marked(g.profile.Nick, g.id), Address: g.address, Here: time.Since(g.came), Away: g.line == nil,
	}
	if g.room != nil {
		v.Room = g.room.id
	}
	if g.line != nil {
		v.Ping = time.Duration(g.line.ping.Load())
	}
	return v
}

func (l *Lobby) LimitRooms(n int) error { return l.do(func() { l.limit = max(0, n) }) }

func (l *Lobby) Shut(on bool) error { return l.do(func() { l.shut = on }) }

func (l *Lobby) CloseRoom(id uint32) (found bool, err error) {
	err = l.do(func() {
		if i := slices.IndexFunc(l.rooms, func(r *room) bool { return r.id == id }); i >= 0 {
			found = true
			l.dissolve(l.rooms[i], protocol.ClosedByAdmin)
		}
	})
	return found, err
}

func (l *Lobby) RemoveGuest(id uint32) (found bool, err error) {
	err = l.do(func() {
		g := l.guestByID(id)
		if found = g != nil; !found {
			return
		}
		if g.line != nil {
			g.line.dismiss(protocol.RemovedByAdmin)
		}
		l.forget(g)
	})
	return found, err
}

func (l *Lobby) Announce(text string) error {
	data := protocol.Encode(&protocol.Announcement{Text: protocol.CleanText(text, protocol.MaxAnnouncement)})
	return l.do(func() {
		for _, g := range l.guests {
			if g.line != nil {
				g.line.send(data)
			}
		}
	})
}
