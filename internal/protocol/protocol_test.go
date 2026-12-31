package protocol

import (
	"bytes"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"

	"tzod/internal/sim"
)

func samples() []Message {
	body := sim.BodyState{
		ID: 7, Kind: sim.KindTank, PlayerID: 3, Pos: sim.Vec2{X: 1.5, Y: -2}, Dir: sim.Vec2{X: 1},
		Velocity: sim.Vec2{X: 200, Y: 0.1}, Rotation: -3.4, Health: 99.5, HealthMax: 100,
		Corner: 2, Weapon: sim.KindGauss, Aim: 1, AimSpeed: 2, Charge: 0.5, Flags: sim.FlagShield | sim.FlagLight,
		Shots: 3, Reload: 7,
		ShotSerial: 9, ProjSerial: 11,
	}
	item := sim.ItemState{ID: 9, Kind: sim.KindHealth, Pos: sim.Vec2{X: 5}, Dir: sim.Vec2{Y: 1}, Visible: true, Boosted: true}
	settings := RoomSettings{Map: 260, Seats: 8, Bots: 3, Difficulty: 2, Teams: 4, Frags: 300, Minutes: 400, Night: true, Heavy: true}
	return []Message{
		&Hello{Version: Version, Proof: [32]byte{5, 31: 6}, Token: [16]byte{7, 15: 8}, Nick: "Танкист", Class: "heavy", Skin: "red", Team: 4},
		&Input{Seq: 9, Ping: 300, Control: sim.Control{Steering: sim.Vec2{Y: 1}, Gas: -1, WeaponAngle: 2, Attack: true, Light: true}},
		&Input{Seq: 10, Control: sim.Control{RotateWeapon: true, Pickup: true, Reload: true}},
		&Welcome{PlayerID: 3, TickRate: 60, Tick: 1 << 40, Map: "dm1", MapHash: [32]byte{1, 31: 2}, Night: true, FragLimit: 10, TimeLimit: 600, Removed: []uint32{4, 5}, Bodies: []sim.BodyState{body}, Items: []sim.ItemState{item}},
		&Players{Players: []Player{{ID: 3, Nick: "a", Class: "default", Skin: "blue", Team: 2, Bot: true, Score: -3, Deaths: 8, Ping: 400}}},
		&Snapshot{Tick: 5, InputSeq: 6, Bodies: []sim.BodyState{body, body}, Items: []sim.ItemState{item},
			Projectiles: []Projectile{{ID: 1, Owner: 3, Serial: 4, Kind: sim.KindDisk, Boosted: true, Pos: sim.Vec2{X: 1}, Velocity: sim.Vec2{Y: 2}, KindState: 2.5}},
			Removed:     []sim.Removed{{ID: 1, By: 2, Kind: sim.KindBrick, Pos: sim.Vec2{X: 3, Y: 4}, Destroyed: true}},
			Events: []sim.Event{
				{Type: sim.EventHit, Kind: sim.KindRocket, Flag: true, ID: 1, Body: 2, Pos: sim.Vec2{X: 1}, Dir: sim.Vec2{Y: 1}, Value: 3},
				{Type: sim.EventLaunch, Kind: sim.KindRocket, ID: 1, Player: 3, Serial: 5},
				{Type: sim.EventShoot, Kind: sim.KindRockets, ID: 1, Player: 3, Shot: 7},
				{Type: sim.EventKill, ID: 4, Player: 3},
			}},
		&RoundEnd{NextIn: 8},
		&Chat{PlayerID: 3, Text: "привет"},
		&Snapshot{},
		&Challenge{Version: Version, Locked: true, Nonce: [16]byte{1, 15: 2}},
		&MapRequest{Hash: [32]byte{3, 31: 4}},
		&Session{Token: [16]byte{1, 15: 2}, Guest: 0xBEEF, Maps: []string{"dm1", "Арена"}},
		&Rooms{Online: 300, Rooms: []RoomInfo{{ID: 7, Owner: "Танкист", Map: 300, Players: 2, Seats: 16, Bots: 3, Quick: true, Playing: true, Locked: true}, {ID: 8}}},
		&Room{ID: 7, Owner: 9, Quick: true, Playing: true, Locked: true, Settings: settings, Members: []Member{{ID: 9, Nick: "a", Class: "heavy", Skin: "red", Team: 2, Ready: true, Away: true}}},
		&Room{},
		&Outside{Reason: Idle},
		&Notice{Text: RoomFull},
		&Announcement{Text: "Перезапуск"},
		&Order{Action: ActChange, Target: 5, On: true, Password: "secret", Settings: settings},
		&Profile{Nick: "a", Class: "heavy", Skin: "red"},
		&Wake{Seconds: 60},
		&Echo{Seq: 1 << 30},
	}
}

func TestRoundTrip(t *testing.T) {
	for _, m := range samples() {
		data := Encode(m)
		got, err := Decode(data)
		if err != nil {
			t.Errorf("%T: %v", m, err)
			continue
		}
		if !reflect.DeepEqual(got, m) {
			t.Errorf("got %+v, want %+v", got, m)
		}
		for n := range data {
			if _, err := Decode(data[:n]); err == nil {
				t.Errorf("%T cut to %d of %d bytes is accepted", m, n, len(data))
			}
		}
		if _, err := Decode(append(data, 0)); err == nil {
			t.Errorf("%T with an extra byte is accepted", m)
		}
	}
}

func TestMapMessage(t *testing.T) {
	for _, packed := range []string{"", "some bytes"} {
		m, err := Decode(Encode(&Map{Packed: []byte(packed)}))
		if err != nil {
			t.Fatal(err)
		}
		if got := string(m.(*Map).Packed); got != packed {
			t.Errorf("got %q, want %q", got, packed)
		}
	}
}

func TestKey(t *testing.T) {
	if k, err := NewKey(""); k != nil || err != nil {
		t.Errorf("a key without a password: %v, %v", k, err)
	}
	key, err := NewKey("secret")
	if err != nil {
		t.Fatal(err)
	}
	other, err := NewKey("Secret")
	if err != nil {
		t.Fatal(err)
	}
	nonce := [16]byte{1}
	proof := key.Proof(nonce)
	if !key.Check(nonce, proof) {
		t.Error("the right password is refused")
	}
	if key.Check([16]byte{2}, proof) {
		t.Error("a proof works for another connection")
	}
	if other.Check(nonce, proof) || key.Check(nonce, [32]byte{}) || key.Check(nonce, Key(nil).Proof(nonce)) {
		t.Error("a wrong password is accepted")
	}
}

func FuzzDecode(f *testing.F) {
	for _, m := range samples() {
		f.Add(Encode(m))
	}
	f.Add(Encode(&Map{Packed: []byte("map")}))
	f.Fuzz(func(t *testing.T, data []byte) {
		m, err := Decode(data)
		if err != nil {
			return
		}
		again, err := Decode(Encode(m))
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(Encode(again), Encode(m)) {
			t.Error("message changes after encoding")
		}
	})
}

func TestLongTextIsCutBetweenCharacters(t *testing.T) {
	for _, char := range []string{"a", "я", "語", "😀"} {
		for shift := range 4 {
			text := strings.Repeat("x", shift) + strings.Repeat(char, 255)
			m, err := Decode(Encode(&Chat{PlayerID: 1, Text: text}))
			if err != nil {
				t.Fatal(err)
			}
			got := m.(*Chat).Text
			if !utf8.ValidString(got) || !strings.HasPrefix(text, got) || len(got) <= 255-len(char) {
				t.Errorf("%q after %d bytes: got %d bytes, %q at the end", char, shift, len(got), got[len(got)-4:])
			}
		}
	}
}

func TestSnapshotForPlayer(t *testing.T) {
	s := &Snapshot{
		Bodies:      []sim.BodyState{{ID: 1, PlayerID: 3, Shots: 1, Reload: 2, ShotSerial: 3, ProjSerial: 4}},
		Projectiles: []Projectile{{ID: 5, Owner: 3, Serial: 6, KindState: 7}},
	}
	full := len(Encode(s))
	if own := s.For(3); !reflect.DeepEqual(own, s) {
		t.Errorf("the owner gets %+v", own)
	}
	for _, player := range []uint32{0, 4} {
		other := s.For(player)
		if other.Bodies[0] != (sim.BodyState{ID: 1, PlayerID: 3}) || other.Projectiles[0] != (Projectile{ID: 5}) {
			t.Errorf("player %d gets %+v", player, other)
		}
		if n := len(Encode(other)); n != full-30 {
			t.Errorf("%d bytes instead of %d", n, full-30)
		}
	}
	if s.Bodies[0].Shots != 1 || s.Projectiles[0].Owner != 3 {
		t.Error("the common snapshot has changed")
	}
}

func TestLaunchHidesItsOwner(t *testing.T) {
	launch := sim.Event{Type: sim.EventLaunch, ID: 5, Player: 3, Serial: 6}
	hit := sim.Event{Type: sim.EventHit, ID: 5, Body: 3}
	kill := sim.Event{Type: sim.EventKill, ID: 4, Player: 3}
	s := &Snapshot{Events: []sim.Event{launch, hit, kill}}
	if got := s.For(3).Events; got[0] != launch {
		t.Errorf("the owner gets %+v", got[0])
	}
	for _, player := range []uint32{0, 4} {
		got := s.For(player).Events
		if got[0] != (sim.Event{Type: sim.EventLaunch, ID: 5}) {
			t.Errorf("player %d gets %+v", player, got[0])
		}
		if got[2] != kill {
			t.Errorf("player %d does not know the killer: %+v", player, got[2])
		}
		if got[1] != hit {
			t.Errorf("player %d: another event has changed to %+v", player, got[1])
		}
	}
	if s.Events[0] != launch {
		t.Error("the common snapshot has changed")
	}
}

func TestShotNumberIsHiddenFromOthers(t *testing.T) {
	const deadTank, aliveTank, turret = 1, 2, 3
	s := &Snapshot{
		Bodies: []sim.BodyState{{ID: aliveTank, PlayerID: 4}},
		Events: []sim.Event{
			{Type: sim.EventShoot, ID: deadTank, Shot: 8, Player: 3},
			{Type: sim.EventShoot, ID: aliveTank, Shot: 9, Player: 4},
			{Type: sim.EventShoot, ID: turret},
			{Type: sim.EventReload, ID: aliveTank, Shot: 9, Player: 4},
		},
	}
	for player, want := range map[uint32][4]uint32{3: {8, 0, 0, 0}, 4: {0, 9, 0, 9}, 5: {}, 0: {}} {
		got := s.For(player).Events
		if refs := [4]uint32{got[0].Shot, got[1].Shot, got[2].Shot, got[3].Shot}; refs != want {
			t.Errorf("player %d gets %v, want %v", player, refs, want)
		}
	}
}
