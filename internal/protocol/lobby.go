package protocol

import (
	"cmp"
	"fmt"
	"strings"
	"unicode"
)

const (
	RoomFull    = "the room is full"
	RoomGone    = "the room is closed"
	NoRooms     = "there are no free rooms"
	NotOwner    = "only the owner of the room can do this"
	NotReady    = "too few players are ready"
	NotNow      = "this is impossible during the game"
	Removed     = "the owner of the room has removed you"
	GameFailed  = "the game has failed on the server"
	OtherPlace  = "you have joined from another place"
	LobbyClosed = "the server is closing"

	ClosedByOwner  = "the owner has closed the room"
	ClosedByAdmin  = "the administrator has closed the room"
	RemovedByAdmin = "the administrator has removed you from the server"
	NobodyNew      = "the server accepts nobody new now, try again later"

	RoomLocked   = "the password of the room is wrong"
	TooManyTries = "too many wrong passwords, try again later"

	MaxNick       = 24
	marksNickRoom = 18

	MaxRoomPassword = 32
	MaxAnnouncement = 90
)

type Action byte

const (
	ActQuick Action = iota + 1
	ActCreate
	ActJoin
	ActLeave
	ActChange
	ActReady
	ActTeam
	ActStart
	ActRemove
	ActEnter
	ActLock
	ActReset
	ActHere
	ActClose
)

type Session struct {
	Token [16]byte
	Guest uint32
	Maps  []string
}

type Rooms struct {
	Online uint16
	Rooms  []RoomInfo
}

type RoomInfo struct {
	ID      uint32
	Owner   string
	Map     uint16
	Players uint8
	Seats   uint8
	Bots    uint8
	Quick   bool
	Playing bool
	Locked  bool
}

type RoomSettings struct {
	Map        uint16
	Seats      uint8
	Bots       uint8
	Difficulty uint8
	Teams      uint8
	Frags      uint16
	Minutes    uint16
	Night      bool
	Heavy      bool
}

type Room struct {
	ID       uint32
	Owner    uint32
	Quick    bool
	Playing  bool
	Locked   bool
	Settings RoomSettings
	Members  []Member
}

type Member struct {
	ID    uint32
	Nick  string
	Class string
	Skin  string
	Team  uint8
	Ready bool
	Away  bool
}

type Outside struct {
	Reason string
}

type Notice struct {
	Text string
}

type Announcement struct {
	Text string
}

type Order struct {
	Action   Action
	Target   uint32
	On       bool
	Password string
	Settings RoomSettings
}

type Wake struct {
	Seconds uint16
}

type Echo struct {
	Seq uint32
}

type Profile struct {
	Nick  string
	Class string
	Skin  string
}

func CleanNick(s string) string { return cmp.Or(CleanText(s, MaxNick), "Player") }

func CleanText(s string, limit int) string {
	s = strings.Map(func(r rune) rune {
		if !unicode.IsPrint(r) || r == unicode.ReplacementChar {
			return -1
		}
		return r
	}, s)
	runes := []rune(strings.TrimSpace(s))
	return string(runes[:min(len(runes), limit)])
}

func ReadyNeeded(players int) int { return max((players+1)/2, min(players, 2)) }

func Marked(nick string, guest uint32) string {
	return fmt.Sprintf("%s #%04X", CleanText(nick, marksNickRoom), guest)
}

func (*Session) kind() byte      { return kindSession }
func (*Rooms) kind() byte        { return kindRooms }
func (*Room) kind() byte         { return kindRoom }
func (*Outside) kind() byte      { return kindOutside }
func (*Notice) kind() byte       { return kindNotice }
func (*Order) kind() byte        { return kindOrder }
func (*Profile) kind() byte      { return kindProfile }
func (*Announcement) kind() byte { return kindAnnouncement }
func (*Wake) kind() byte         { return kindWake }
func (*Echo) kind() byte         { return kindEcho }

func (m *Wake) append(b []byte) []byte { return le.AppendUint16(b, m.Seconds) }
func (m *Wake) read(r *reader)         { m.Seconds = r.uint16() }

func (m *Echo) append(b []byte) []byte { return le.AppendUint32(b, m.Seq) }
func (m *Echo) read(r *reader)         { m.Seq = r.uint32() }

func (m *Session) append(b []byte) []byte {
	b = le.AppendUint32(append(b, m.Token[:]...), m.Guest)
	return appendList(b, m.Maps, appendString)
}

func (m *Session) read(r *reader) {
	copy(m.Token[:], r.take(len(m.Token)))
	m.Guest, m.Maps = r.uint32(), readList(r, r.string)
}

func (m *Rooms) append(b []byte) []byte {
	return appendList(le.AppendUint16(b, m.Online), m.Rooms, func(b []byte, x RoomInfo) []byte {
		b = appendString(le.AppendUint32(b, x.ID), x.Owner)
		b = append(le.AppendUint16(b, x.Map), x.Players, x.Seats, x.Bots)
		return appendBool(appendBool(appendBool(b, x.Quick), x.Playing), x.Locked)
	})
}

func (m *Rooms) read(r *reader) {
	m.Online = r.uint16()
	m.Rooms = readList(r, func() RoomInfo {
		return RoomInfo{
			ID: r.uint32(), Owner: r.string(), Map: r.uint16(), Players: r.byte(), Seats: r.byte(), Bots: r.byte(),
			Quick: r.bool(), Playing: r.bool(), Locked: r.bool(),
		}
	})
}

func appendSettings(b []byte, s RoomSettings) []byte {
	b = append(le.AppendUint16(b, s.Map), s.Seats, s.Bots, s.Difficulty, s.Teams)
	b = le.AppendUint16(le.AppendUint16(b, s.Frags), s.Minutes)
	return appendBool(appendBool(b, s.Night), s.Heavy)
}

func (r *reader) settings() RoomSettings {
	return RoomSettings{
		Map: r.uint16(), Seats: r.byte(), Bots: r.byte(), Difficulty: r.byte(), Teams: r.byte(),
		Frags: r.uint16(), Minutes: r.uint16(), Night: r.bool(), Heavy: r.bool(),
	}
}

func (m *Room) append(b []byte) []byte {
	b = le.AppendUint32(le.AppendUint32(b, m.ID), m.Owner)
	b = appendSettings(appendBool(appendBool(appendBool(b, m.Quick), m.Playing), m.Locked), m.Settings)
	return appendList(b, m.Members, func(b []byte, x Member) []byte {
		b = appendString(appendString(appendString(le.AppendUint32(b, x.ID), x.Nick), x.Class), x.Skin)
		return appendBool(appendBool(append(b, x.Team), x.Ready), x.Away)
	})
}

func (m *Room) read(r *reader) {
	m.ID, m.Owner, m.Quick, m.Playing, m.Locked, m.Settings = r.uint32(), r.uint32(), r.bool(), r.bool(), r.bool(), r.settings()
	m.Members = readList(r, func() Member {
		return Member{
			ID: r.uint32(), Nick: r.string(), Class: r.string(), Skin: r.string(),
			Team: r.byte(), Ready: r.bool(), Away: r.bool(),
		}
	})
}

func (m *Outside) append(b []byte) []byte { return appendString(b, m.Reason) }
func (m *Outside) read(r *reader)         { m.Reason = r.string() }

func (m *Notice) append(b []byte) []byte { return appendString(b, m.Text) }
func (m *Notice) read(r *reader)         { m.Text = r.string() }

func (m *Announcement) append(b []byte) []byte { return appendString(b, m.Text) }
func (m *Announcement) read(r *reader)         { m.Text = r.string() }

func (m *Order) append(b []byte) []byte {
	return appendSettings(appendString(appendBool(le.AppendUint32(append(b, byte(m.Action)), m.Target), m.On), m.Password), m.Settings)
}

func (m *Order) read(r *reader) {
	m.Action, m.Target, m.On, m.Password, m.Settings = Action(r.byte()), r.uint32(), r.bool(), r.string(), r.settings()
}

func (m *Profile) append(b []byte) []byte {
	return appendString(appendString(appendString(b, m.Nick), m.Class), m.Skin)
}

func (m *Profile) read(r *reader) { m.Nick, m.Class, m.Skin = r.string(), r.string(), r.string() }
