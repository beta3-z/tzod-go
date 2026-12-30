// Package protocol defines messages between the client and the server.
// A message is one type byte followed by little-endian fields.
package protocol

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"slices"
	"unicode/utf8"

	"tzod/internal/sim"
)

// Version changes with every incompatible change of the format.
const Version = 8

// Message is any of the types below.
type Message interface {
	kind() byte
	append(b []byte) []byte
	read(r *reader)
}

const (
	kindHello byte = iota + 1
	kindInput
	kindWelcome
	kindPlayers
	kindSnapshot
	kindRoundEnd
	kindChat
	kindChallenge
	kindMapRequest
	kindMap
)

// Challenge is the first message of the server.
type Challenge struct {
	Version uint16
	Locked  bool     // a password is needed
	Nonce   [16]byte // is different for every connection
}

// Hello is the first message of a client, the answer to Challenge.
type Hello struct {
	Version uint16
	Proof   [32]byte // see Key.Proof, zeros if there is no password
	Nick    string
	Class   string
	Skin    string
	Team    uint8 // 0 is none
}

// Input is what the player does during one tick. The server applies inputs in
// order, one per tick.
type Input struct {
	Seq     uint32
	Control sim.Control
}

// Welcome starts a round. It is the first message of the server, and it comes
// again when the next round begins.
type Welcome struct {
	PlayerID  uint32
	TickRate  uint16
	Tick      uint64
	Map       string
	MapHash   [32]byte // SHA-256 of the map file
	Night     bool
	FragLimit uint16
	TimeLimit uint16   // seconds
	Removed   []uint32 // bodies of the map that do not exist any more
	Bodies    []sim.BodyState
	Items     []sim.ItemState
}

// MapRequest asks for the map of the round if the client does not have it.
type MapRequest struct {
	Hash [32]byte
}

// Map is the answer to MapRequest. The server sends Welcome again after it,
// so the client may skip everything until then.
type Map struct {
	Packed []byte // see mapfile.Unpack, empty if the map cannot be sent
}

// Players is sent when the list of players or their data changes.
type Players struct {
	Players []Player
}

// Player describes a participant of the match.
type Player struct {
	ID     uint32
	Nick   string
	Class  string
	Skin   string
	Team   uint8
	Bot    bool
	Score  int32
	Deaths uint32
}

// Snapshot is the state of the world after a tick. Bodies lists all tanks and
// turrets that act, and other bodies that have changed since the previous
// snapshot. Items lists only changes. Projectiles lists everything in flight.
type Snapshot struct {
	Tick        uint64
	InputSeq    uint32 // last input applied for the receiver
	Bodies      []sim.BodyState
	Items       []sim.ItemState
	Projectiles []Projectile
	Removed     []sim.Removed
	Events      []sim.Event
}

// Projectile is a flying projectile.
type Projectile struct {
	ID       uint32
	Kind     sim.Kind
	Boosted  bool
	Pos      sim.Vec2
	Velocity sim.Vec2

	// Only the shooter gets these, to predict the projectile. They are zero
	// for everyone else.
	Owner     uint32  // player ID
	Serial    uint32  // number of the projectile, see sim.Projectile
	KindState float32 // state of some kinds, see sim.Projectile
}

// Bits of the byte with the flags of a projectile.
const (
	projectileBoosted = 1 << iota
	projectileOwn
)

const (
	eventFlag = 1 << iota
	eventSerial
)

// For returns the snapshot for a player: what only the owner of a tank needs
// for the prediction is left out for the rest.
func (m *Snapshot) For(player uint32) *Snapshot {
	s := *m
	s.Bodies = slices.Clone(m.Bodies)
	for i := range s.Bodies {
		if b := &s.Bodies[i]; player == 0 || b.PlayerID != player {
			b.Shots, b.Reload, b.ShotSerial, b.ProjSerial = 0, 0, 0, 0
		}
	}
	s.Projectiles = slices.Clone(m.Projectiles)
	for i := range s.Projectiles {
		if p := &s.Projectiles[i]; player == 0 || p.Owner != player {
			p.Owner, p.Serial, p.KindState = 0, 0, 0
		}
	}
	s.Events = slices.Clone(m.Events)
	for i := range s.Events {
		if e := &s.Events[i]; e.Type == sim.EventLaunch && (player == 0 || e.Ref != player) {
			e.Ref, e.Serial = 0, 0
		}
	}
	return &s
}

// RoundEnd tells that the round is over.
type RoundEnd struct {
	NextIn uint16 // seconds before the next round
}

// Chat is a text of a player. The server fills in PlayerID, 0 is a scenario.
type Chat struct {
	PlayerID uint32
	Text     string
}

// Encode returns the binary form of a message.
func Encode(m Message) []byte { return m.append([]byte{m.kind()}) }

// Decode parses a message received from the network.
func Decode(data []byte) (Message, error) {
	if len(data) == 0 {
		return nil, errors.New("empty message")
	}
	var m Message
	switch data[0] {
	case kindHello:
		m = &Hello{}
	case kindInput:
		m = &Input{}
	case kindWelcome:
		m = &Welcome{}
	case kindPlayers:
		m = &Players{}
	case kindSnapshot:
		m = &Snapshot{}
	case kindRoundEnd:
		m = &RoundEnd{}
	case kindChat:
		m = &Chat{}
	case kindChallenge:
		m = &Challenge{}
	case kindMapRequest:
		m = &MapRequest{}
	case kindMap:
		m = &Map{}
	default:
		return nil, fmt.Errorf("unknown message type %d", data[0])
	}
	r := &reader{data: data[1:]}
	m.read(r)
	if r.bad {
		return nil, fmt.Errorf("message type %d is truncated", data[0])
	}
	if len(r.data) != 0 {
		return nil, fmt.Errorf("message type %d has %d extra bytes", data[0], len(r.data))
	}
	return m, nil
}

func (*Hello) kind() byte    { return kindHello }
func (*Input) kind() byte    { return kindInput }
func (*Welcome) kind() byte  { return kindWelcome }
func (*Players) kind() byte  { return kindPlayers }
func (*Snapshot) kind() byte { return kindSnapshot }
func (*RoundEnd) kind() byte { return kindRoundEnd }
func (*Chat) kind() byte     { return kindChat }

func (*Challenge) kind() byte  { return kindChallenge }
func (*MapRequest) kind() byte { return kindMapRequest }
func (*Map) kind() byte        { return kindMap }

func (m *Challenge) append(b []byte) []byte {
	return append(appendBool(le.AppendUint16(b, m.Version), m.Locked), m.Nonce[:]...)
}

func (m *Challenge) read(r *reader) {
	m.Version, m.Locked = r.uint16(), r.bool()
	copy(m.Nonce[:], r.take(len(m.Nonce)))
}

func (m *MapRequest) append(b []byte) []byte { return append(b, m.Hash[:]...) }
func (m *MapRequest) read(r *reader)         { copy(m.Hash[:], r.take(len(m.Hash))) }

func (m *Map) append(b []byte) []byte { return append(b, m.Packed...) }
func (m *Map) read(r *reader)         { m.Packed = r.take(len(r.data)) }

func (m *Hello) append(b []byte) []byte {
	b = append(le.AppendUint16(b, m.Version), m.Proof[:]...)
	b = appendString(b, m.Nick)
	b = appendString(b, m.Class)
	return append(appendString(b, m.Skin), m.Team)
}

func (m *Hello) read(r *reader) {
	m.Version = r.uint16()
	copy(m.Proof[:], r.take(len(m.Proof)))
	m.Nick, m.Class, m.Skin, m.Team = r.string(), r.string(), r.string(), r.byte()
}

const (
	flagRotateWeapon = 1 << iota
	flagAttack
	flagPickup
	flagLight
)

func (m *Input) append(b []byte) []byte {
	c := m.Control
	b = le.AppendUint32(b, m.Seq)
	b = appendVec(b, c.Steering)
	b = appendFloat(b, c.Gas)
	b = appendFloat(b, c.WeaponAngle)
	var flags byte
	for _, f := range []struct {
		set bool
		bit byte
	}{{c.RotateWeapon, flagRotateWeapon}, {c.Attack, flagAttack}, {c.Pickup, flagPickup}, {c.Light, flagLight}} {
		if f.set {
			flags |= f.bit
		}
	}
	return append(b, flags)
}

func (m *Input) read(r *reader) {
	m.Seq = r.uint32()
	m.Control.Steering = r.vec()
	m.Control.Gas = r.float()
	m.Control.WeaponAngle = r.float()
	flags := r.byte()
	m.Control.RotateWeapon = flags&flagRotateWeapon != 0
	m.Control.Attack = flags&flagAttack != 0
	m.Control.Pickup = flags&flagPickup != 0
	m.Control.Light = flags&flagLight != 0
}

func (m *Welcome) append(b []byte) []byte {
	b = le.AppendUint32(b, m.PlayerID)
	b = le.AppendUint16(b, m.TickRate)
	b = le.AppendUint64(b, m.Tick)
	b = appendString(b, m.Map)
	b = append(b, m.MapHash[:]...)
	b = appendBool(b, m.Night)
	b = le.AppendUint16(b, m.FragLimit)
	b = le.AppendUint16(b, m.TimeLimit)
	b = appendList(b, m.Removed, le.AppendUint32)
	b = appendList(b, m.Bodies, appendBody)
	return appendList(b, m.Items, appendItem)
}

func (m *Welcome) read(r *reader) {
	m.PlayerID = r.uint32()
	m.TickRate = r.uint16()
	m.Tick = r.uint64()
	m.Map = r.string()
	copy(m.MapHash[:], r.take(len(m.MapHash)))
	m.Night = r.bool()
	m.FragLimit, m.TimeLimit = r.uint16(), r.uint16()
	m.Removed = readList(r, r.uint32)
	m.Bodies = readList(r, r.body)
	m.Items = readList(r, r.item)
}

func (m *Players) append(b []byte) []byte {
	return appendList(b, m.Players, func(b []byte, p Player) []byte {
		b = le.AppendUint32(b, p.ID)
		b = appendString(b, p.Nick)
		b = appendString(b, p.Class)
		b = appendString(b, p.Skin)
		b = append(b, p.Team)
		b = appendBool(b, p.Bot)
		b = le.AppendUint32(b, uint32(p.Score))
		return le.AppendUint32(b, p.Deaths)
	})
}

func (m *Players) read(r *reader) {
	m.Players = readList(r, func() Player {
		return Player{
			ID: r.uint32(), Nick: r.string(), Class: r.string(), Skin: r.string(),
			Team: r.byte(), Bot: r.bool(), Score: int32(r.uint32()), Deaths: r.uint32(),
		}
	})
}

func (m *Snapshot) append(b []byte) []byte {
	b = le.AppendUint64(b, m.Tick)
	b = le.AppendUint32(b, m.InputSeq)
	b = appendList(b, m.Bodies, appendBody)
	b = appendList(b, m.Items, appendItem)
	b = appendList(b, m.Projectiles, func(b []byte, x Projectile) []byte {
		b = le.AppendUint32(b, x.ID)
		var flags byte
		if x.Boosted {
			flags |= projectileBoosted
		}
		own := x.Owner != 0 || x.Serial != 0 || x.KindState != 0
		if own {
			flags |= projectileOwn
		}
		b = append(b, byte(x.Kind), flags)
		b = appendVec(appendVec(b, x.Pos), x.Velocity)
		if own {
			b = le.AppendUint32(b, x.Owner)
			b = le.AppendUint32(b, x.Serial)
			b = appendFloat(b, x.KindState)
		}
		return b
	})
	b = appendList(b, m.Removed, func(b []byte, x sim.Removed) []byte {
		b = le.AppendUint32(b, x.ID)
		b = le.AppendUint32(b, x.By)
		b = append(b, byte(x.Kind))
		b = appendVec(b, x.Pos)
		return appendBool(b, x.Destroyed)
	})
	return appendList(b, m.Events, func(b []byte, x sim.Event) []byte {
		b = append(b, byte(x.Type), byte(x.Kind))
		var flags byte
		if x.Flag {
			flags |= eventFlag
		}
		if x.Serial != 0 {
			flags |= eventSerial
		}
		b = append(b, flags)
		b = le.AppendUint32(b, x.ID)
		b = le.AppendUint32(b, x.Ref)
		b = appendFloat(appendVec(appendVec(b, x.Pos), x.Dir), x.Value)
		if x.Serial != 0 {
			b = le.AppendUint32(b, x.Serial)
		}
		return b
	})
}

func (m *Snapshot) read(r *reader) {
	m.Tick = r.uint64()
	m.InputSeq = r.uint32()
	m.Bodies = readList(r, r.body)
	m.Items = readList(r, r.item)
	m.Projectiles = readList(r, func() Projectile {
		x := Projectile{ID: r.uint32(), Kind: sim.Kind(r.byte())}
		flags := r.byte()
		x.Boosted = flags&projectileBoosted != 0
		x.Pos, x.Velocity = r.vec(), r.vec()
		if flags&projectileOwn != 0 {
			x.Owner, x.Serial, x.KindState = r.uint32(), r.uint32(), r.float()
		}
		return x
	})
	m.Removed = readList(r, func() sim.Removed {
		return sim.Removed{ID: r.uint32(), By: r.uint32(), Kind: sim.Kind(r.byte()), Pos: r.vec(), Destroyed: r.bool()}
	})
	m.Events = readList(r, func() sim.Event {
		x := sim.Event{Type: sim.EventType(r.byte()), Kind: sim.Kind(r.byte())}
		flags := r.byte()
		x.Flag = flags&eventFlag != 0
		x.ID, x.Ref, x.Pos, x.Dir, x.Value = r.uint32(), r.uint32(), r.vec(), r.vec(), r.float()
		if flags&eventSerial != 0 {
			x.Serial = r.uint32()
		}
		return x
	})
}

func (m *RoundEnd) append(b []byte) []byte { return le.AppendUint16(b, m.NextIn) }
func (m *RoundEnd) read(r *reader)         { m.NextIn = r.uint16() }

func (m *Chat) append(b []byte) []byte { return appendString(le.AppendUint32(b, m.PlayerID), m.Text) }
func (m *Chat) read(r *reader)         { m.PlayerID, m.Text = r.uint32(), r.string() }

func appendBody(b []byte, x sim.BodyState) []byte {
	b = le.AppendUint32(b, x.ID)
	b = append(b, byte(x.Kind))
	b = le.AppendUint32(b, x.PlayerID)
	b = appendVec(b, x.Pos)
	b = appendVec(b, x.Dir)
	b = appendVec(b, x.Velocity)
	b = appendFloat(b, x.Rotation)
	b = appendFloat(b, x.Health)
	b = appendFloat(b, x.HealthMax)
	b = append(b, x.Corner, byte(x.Weapon), byte(x.Flags))
	b = appendFloat(b, x.Aim)
	b = appendFloat(b, x.AimSpeed)
	b = appendFloat(b, x.Charge)
	own := x.Shots != 0 || x.Reload != 0 || x.ShotSerial != 0 || x.ProjSerial != 0
	b = appendBool(b, own)
	if !own {
		return b
	}
	b = le.AppendUint16(b, x.Shots)
	b = appendFloat(b, x.Reload)
	b = le.AppendUint32(b, x.ShotSerial)
	return le.AppendUint32(b, x.ProjSerial)
}

func (r *reader) body() sim.BodyState {
	x := sim.BodyState{
		ID: r.uint32(), Kind: sim.Kind(r.byte()), PlayerID: r.uint32(),
		Pos: r.vec(), Dir: r.vec(), Velocity: r.vec(),
		Rotation: r.float(), Health: r.float(), HealthMax: r.float(),
		Corner: r.byte(), Weapon: sim.Kind(r.byte()), Flags: sim.BodyFlags(r.byte()),
		Aim: r.float(), AimSpeed: r.float(), Charge: r.float(),
	}
	if r.bool() {
		x.Shots, x.Reload, x.ShotSerial, x.ProjSerial = r.uint16(), r.float(), r.uint32(), r.uint32()
	}
	return x
}

func appendItem(b []byte, x sim.ItemState) []byte {
	b = le.AppendUint32(b, x.ID)
	b = append(b, byte(x.Kind))
	b = appendVec(appendVec(b, x.Pos), x.Dir)
	return appendBool(appendBool(appendBool(b, x.Visible), x.Dropped), x.Boosted)
}

func (r *reader) item() sim.ItemState {
	return sim.ItemState{
		ID: r.uint32(), Kind: sim.Kind(r.byte()), Pos: r.vec(), Dir: r.vec(),
		Visible: r.bool(), Dropped: r.bool(), Boosted: r.bool(),
	}
}

var le = binary.LittleEndian

func appendFloat(b []byte, x float32) []byte { return le.AppendUint32(b, math.Float32bits(x)) }

func appendVec(b []byte, v sim.Vec2) []byte { return appendFloat(appendFloat(b, v.X), v.Y) }

func appendBool(b []byte, x bool) []byte {
	if x {
		return append(b, 1)
	}
	return append(b, 0)
}

// appendString writes at most 255 bytes. Longer strings are cut between
// characters.
func appendString(b []byte, s string) []byte {
	if n := math.MaxUint8; len(s) > n {
		for n > math.MaxUint8-utf8.UTFMax && !utf8.RuneStart(s[n]) {
			n--
		}
		s = s[:n]
	}
	return append(append(b, byte(len(s))), s...)
}

func appendList[T any](b []byte, list []T, item func([]byte, T) []byte) []byte {
	b = le.AppendUint32(b, uint32(len(list)))
	for _, x := range list {
		b = item(b, x)
	}
	return b
}

// reader returns zero values after the first read past the end.
type reader struct {
	data []byte
	bad  bool
}

func (r *reader) take(n int) []byte {
	if r.bad || n > len(r.data) {
		r.bad = true
		return nil
	}
	b := r.data[:n]
	r.data = r.data[n:]
	return b
}

func (r *reader) byte() byte {
	if b := r.take(1); b != nil {
		return b[0]
	}
	return 0
}

func (r *reader) bool() bool { return r.byte() != 0 }

func (r *reader) uint16() uint16 {
	if b := r.take(2); b != nil {
		return le.Uint16(b)
	}
	return 0
}

func (r *reader) uint32() uint32 {
	if b := r.take(4); b != nil {
		return le.Uint32(b)
	}
	return 0
}

func (r *reader) uint64() uint64 {
	if b := r.take(8); b != nil {
		return le.Uint64(b)
	}
	return 0
}

func (r *reader) float() float32 { return math.Float32frombits(r.uint32()) }

func (r *reader) vec() sim.Vec2 { return sim.Vec2{X: r.float(), Y: r.float()} }

func (r *reader) string() string { return string(r.take(int(r.byte()))) }

// readList grows the list while data lasts, so a forged length is harmless.
func readList[T any](r *reader, item func() T) []T {
	var list []T
	for n := r.uint32(); n > 0; n-- {
		x := item()
		if r.bad {
			return nil
		}
		list = append(list, x)
	}
	return list
}
