package client

import (
	"errors"
	"slices"
	"time"

	"tzod/internal/netclient"
	"tzod/internal/protocol"
	"tzod/internal/sim"
)

const (
	mostMaps    = 4096
	mostRooms   = 1024
	mostMembers = 64

	mostRoomSeats = 16
	mostRoomBots  = 8

	settingsPause = sim.TickRate / 4
	noticeTime    = 8 * sim.TickRate
	newsTime      = 20 * sim.TickRate

	rejoinTime = 28 * time.Second
	herePause  = 10 * sim.TickRate
)

type lobbyState struct {
	me     uint32
	maps   []string
	online int
	rooms  []protocol.RoomInfo
	room   *protocol.Room

	draft, sent protocol.RoomSettings
	sentAt      int
	profile     protocol.Profile
	choosing    bool
	asking      uint32
	key         string
	lock        string
	lockSent    string
	wakeUntil   time.Time
	touchedAt   int
	hereAt      int
	ping        int
	echoAt      time.Time
	echoSeq     uint32
	notice      string
	noticeAt    int
	news        string
	newsAt      int
}

type pass struct {
	server string
	token  [16]byte
}

func (a *app) profile() protocol.Profile {
	return protocol.Profile{Nick: a.set.Nick, Class: a.set.Class, Skin: a.set.Skin}
}

func (a *app) order(o protocol.Order) { a.link.send(&o) }

func (a *app) lobbyMessage(m protocol.Message) (taken bool, err error) {
	if s, ok := m.(*protocol.Session); ok {
		if len(s.Maps) == 0 || len(s.Maps) > mostMaps {
			return true, errNonsense
		}
		a.lobby = &lobbyState{me: s.Guest, maps: s.Maps, profile: a.profile()}
		a.pass, a.retries = pass{a.server, s.Token}, 0
		if a.server != "" {
			a.set.Recent = remember(a.set.Recent, a.server)
			a.saveSettings()
		}
		a.open((*shell).lobbyPage)
		return true, nil
	}
	l := a.lobby
	switch m := m.(type) {
	case *protocol.Rooms, *protocol.Room, *protocol.Outside, *protocol.Notice, *protocol.Wake, *protocol.Echo, *protocol.Announcement:
		if l == nil {
			return true, errors.New("the server sent messages in a wrong order")
		}
		return true, l.take(a, m)
	case *protocol.Welcome:
		return false, nil
	}
	return l != nil && a.game == nil && a.wanted == nil, nil
}

func (l *lobbyState) take(a *app, m protocol.Message) error {
	switch m := m.(type) {
	case *protocol.Rooms:
		if len(m.Rooms) > mostRooms {
			return errNonsense
		}
		l.online, l.rooms = int(m.Online), m.Rooms
	case *protocol.Room:
		if len(m.Members) > mostMembers {
			return errNonsense
		}
		if m.ID == 0 {
			l.room, l.choosing, l.wakeUntil = nil, false, time.Time{}
			break
		}
		if l.room == nil || l.room.ID != m.ID || l.draft == l.sent || m.Playing || m.Owner != l.me {
			l.draft, l.sent = m.Settings, m.Settings
		}
		if m.Playing || m.Owner != l.me {
			l.choosing, l.wakeUntil = false, time.Time{}
		}
		if l.room == nil || l.room.ID != m.ID || m.Owner != l.me {
			l.lock, l.lockSent = "", ""
		}
		l.asking, l.key = 0, ""
		l.room = m
	case *protocol.Wake:
		l.wakeUntil = time.Now().Add(time.Duration(m.Seconds) * time.Second)
	case *protocol.Echo:
		if m.Seq == l.echoSeq && !l.echoAt.IsZero() {
			l.ping, l.echoAt = int(time.Since(l.echoAt).Milliseconds()), time.Time{}
		}
	case *protocol.Outside:
		a.assets.sounds.stopAll()
		a.game, a.wanted, a.chat = nil, nil, nil
		a.open((*shell).lobbyPage)
		if m.Reason != "" {
			l.say(a, m.Reason)
		}
	case *protocol.Notice:
		l.say(a, m.Text)
	case *protocol.Announcement:
		l.news, l.newsAt = shorten(protocol.CleanText(m.Text, protocol.MaxAnnouncement), protocol.MaxAnnouncement), a.ticks
	}
	return nil
}

func (l *lobbyState) say(a *app, text string) {
	l.notice, l.noticeAt = shorten(a.assets.tr(text), 90), a.ticks
}

func (l *lobbyState) newsAtTick(now int) string {
	if now-l.newsAt >= newsTime || l.notice != "" && now-l.noticeAt < noticeTime {
		return ""
	}
	return l.news
}

func (l *lobbyState) mapName(i uint16) string {
	if int(i) < len(l.maps) {
		return l.maps[i]
	}
	return "?"
}

func (l *lobbyState) member(id uint32) *protocol.Member {
	if l.room == nil {
		return nil
	}
	if i := slices.IndexFunc(l.room.Members, func(m protocol.Member) bool { return m.ID == id }); i >= 0 {
		return &l.room.Members[i]
	}
	return nil
}

func (a *app) stepLobby() {
	l := a.lobby
	if l == nil || a.link == nil || a.game != nil {
		return
	}
	if a.ticks%sim.TickRate == 0 {
		l.echoSeq++
		l.echoAt = time.Now()
		a.link.send(&protocol.Echo{Seq: l.echoSeq})
	}
	if l.ruled() && l.touchedAt > l.hereAt && (!l.wakeUntil.IsZero() || a.ticks-l.hereAt >= herePause) {
		l.hereAt, l.wakeUntil = a.ticks, time.Time{}
		a.order(protocol.Order{Action: protocol.ActHere})
	}
	if l.lock != l.lockSent && l.ruled() && a.shell.focus != lockField {
		l.lockSent = l.lock
		a.order(protocol.Order{Action: protocol.ActLock, Password: l.lock})
	}
	if a.ticks-l.sentAt >= settingsPause {
		a.sendSettings()
	}
	if p := a.profile(); p != l.profile && a.shell.focus == "" {
		l.profile = p
		a.link.send(&p)
	}
}

func (l *lobbyState) ruled() bool { return l.room != nil && l.room.Owner == l.me && !l.room.Playing }

func (l *lobbyState) readiness() (ready, needed int) {
	present := 0
	for _, m := range l.room.Members {
		if m.Away {
			continue
		}
		present++
		if m.Ready || m.ID == l.room.Owner {
			ready++
		}
	}
	return ready, protocol.ReadyNeeded(present)
}

func (a *app) resetRoom() {
	l := a.lobby
	l.lock, l.lockSent = "", ""
	l.draft = a.usualRoom()
	l.sent, l.sentAt = l.draft, a.ticks
	a.order(protocol.Order{Action: protocol.ActReset, Settings: l.draft})
}

func (a *app) sendSettings() {
	if l := a.lobby; l.draft != l.sent && l.room != nil {
		l.sent, l.sentAt = l.draft, a.ticks
		a.order(protocol.Order{Action: protocol.ActChange, Settings: l.draft})
	}
}

func (a *app) usualRoom() protocol.RoomSettings {
	set := a.set
	return protocol.RoomSettings{
		Map: uint16(max(0, slices.Index(a.lobby.maps, set.Map))), Seats: mostRoomSeats, Bots: uint8(min(len(set.Roster), mostRoomBots)),
		Difficulty: uint8(set.Difficulty), Frags: uint16(max(0, set.Frags)), Minutes: uint16(max(0, set.Minutes)), Night: set.Night, Heavy: true,
	}
}

var finalReasons = []string{protocol.Idle, protocol.OtherPlace, protocol.WrongPassword, protocol.OldClient, protocol.OldServer, protocol.NobodyNew, protocol.RemovedByAdmin}

func rejoinable(err error) bool { return err == nil || !slices.Contains(finalReasons, err.Error()) }

func (a *app) rejoin() bool {
	_, busy := errors.AsType[netclient.Busy](a.link.err)
	first := a.game == nil && a.lobby == nil && a.retries == 0
	if a.server == "" || !rejoinable(a.link.err) || first && !busy {
		return false
	}
	lost, attempt := a.lostAt, a.retries+1
	if attempt == 1 {
		lost = time.Now()
	}
	gone := time.Since(lost)
	if gone >= rejoinTime {
		return false
	}
	a.joinAfter(a.server, pauseBefore(a.link.err, attempt, gone))
	a.lostAt, a.retries = lost, attempt
	a.notice = a.assets.trf("Connection lost, attempt %d", attempt)
	if busy {
		a.notice = a.assets.trf("The server is busy, attempt %d", attempt)
	}
	return true
}

func pauseBefore(err error, attempt int, gone time.Duration) time.Duration {
	return min(rejoinPause(err, attempt), rejoinTime-gone)
}
