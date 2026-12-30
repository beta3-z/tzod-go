package client

import (
	"slices"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"
)

type action string

const (
	actForward action = "forward"
	actBack    action = "back"
	actLeft    action = "left"
	actRight   action = "right"
	actFire    action = "fire"
	actReload  action = "reload"
	actPickup  action = "pickup"
	actLights  action = "lights"
	actGunL    action = "gunLeft"
	actGunC    action = "gunCenter"
	actGunR    action = "gunRight"
	actChat    action = "chat"
	actScores  action = "scores"
)

type actionInfo struct {
	id    action
	label string
	keys  [2]ebiten.Key
}

var actions = []actionInfo{
	{actForward, "Forward", [2]ebiten.Key{ebiten.KeyW, ebiten.KeyArrowUp}},
	{actBack, "Backward", [2]ebiten.Key{ebiten.KeyS, ebiten.KeyArrowDown}},
	{actLeft, "Left", [2]ebiten.Key{ebiten.KeyA, ebiten.KeyArrowLeft}},
	{actRight, "Right", [2]ebiten.Key{ebiten.KeyD, ebiten.KeyArrowRight}},
	{actFire, "Shoot", [2]ebiten.Key{ebiten.KeySpace, -1}},
	{actReload, "Reload", [2]ebiten.Key{ebiten.KeyR, -1}},
	{actPickup, "Swap the weapon", [2]ebiten.Key{ebiten.KeyE, -1}},
	{actLights, "Headlights", [2]ebiten.Key{ebiten.KeyF, -1}},
	{actGunL, "Turn the gun left", [2]ebiten.Key{ebiten.KeyDigit1, -1}},
	{actGunC, "Gun forward", [2]ebiten.Key{ebiten.KeyDigit2, -1}},
	{actGunR, "Turn the gun right", [2]ebiten.Key{ebiten.KeyDigit3, -1}},
	{actChat, "Chat", [2]ebiten.Key{ebiten.KeyT, ebiten.KeyEnter}},
	{actScores, "Scores", [2]ebiten.Key{ebiten.KeyTab, -1}},
}

type bindings map[action][2]string

func keyName(k ebiten.Key) string {
	if k < 0 {
		return ""
	}
	return k.String()
}

func keyByName(name string) ebiten.Key {
	var k ebiten.Key
	if name == "" || k.UnmarshalText([]byte(name)) != nil {
		return -1
	}
	return k
}

func (b bindings) keys(id action) [2]ebiten.Key {
	if names, ok := b[id]; ok {
		return [2]ebiten.Key{keyByName(names[0]), keyByName(names[1])}
	}
	i := slices.IndexFunc(actions, func(a actionInfo) bool { return a.id == id })
	usual := actions[i].keys
	for i, k := range usual {
		if b.chosen(k) {
			usual[i] = -1
		}
	}
	return usual
}

func (b bindings) chosen(key ebiten.Key) bool {
	for _, names := range b {
		if key >= 0 && slices.ContainsFunc(names[:], func(name string) bool { return keyByName(name) == key }) {
			return true
		}
	}
	return false
}

func reserved(k ebiten.Key) bool {
	return k == ebiten.KeyEscape || k == ebiten.KeyF3 || k == ebiten.KeyF11 || k == ebiten.KeyMeta || k == ebiten.KeyMetaLeft || k == ebiten.KeyMetaRight
}

func (b bindings) with(id action, place int, key ebiten.Key) bindings {
	changed := bindings{}
	for _, a := range actions {
		keys := b.keys(a.id)
		for i := range keys {
			if keys[i] == key {
				keys[i] = -1
			}
		}
		if a.id == id {
			keys[place] = key
		} else if _, saved := b[a.id]; !saved {
			continue
		}
		if keys != a.keys {
			changed[a.id] = [2]string{keyName(keys[0]), keyName(keys[1])}
		}
	}
	return changed
}

func (b bindings) without(key ebiten.Key) bindings {
	changed := bindings{}
	for _, a := range actions {
		keys := b.keys(a.id)
		for i := range keys {
			if keys[i] == key {
				keys[i] = -1
			}
		}
		changed[a.id] = [2]string{keyName(keys[0]), keyName(keys[1])}
	}
	return changed
}

type screenKey struct{ taken bool }

func (s *screenKey) step(system string, held, pressed func(ebiten.Key) bool) (toggle bool) {
	chord := system == "darwin" && pressed(ebiten.KeyF) && held(ebiten.KeyControl) && held(ebiten.KeyMeta)
	s.taken = chord || s.taken && held(ebiten.KeyF)
	return chord || pressed(ebiten.KeyF11)
}

func (b bindings) held(id action) bool {
	keys := b.keys(id)
	return keys[0] >= 0 && ebiten.IsKeyPressed(keys[0]) || keys[1] >= 0 && ebiten.IsKeyPressed(keys[1])
}

func (b bindings) pressed(id action) bool {
	keys := b.keys(id)
	return keys[0] >= 0 && inpututil.IsKeyJustPressed(keys[0]) || keys[1] >= 0 && inpututil.IsKeyJustPressed(keys[1])
}
