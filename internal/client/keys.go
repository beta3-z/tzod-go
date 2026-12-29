package client

import (
	"slices"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"
)

// action is what a key does during the game.
type action string

const (
	actForward action = "forward"
	actBack    action = "back"
	actLeft    action = "left"
	actRight   action = "right"
	actFire    action = "fire"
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
	keys  [2]ebiten.Key // by default, -1 is none
}

// actions are in the order of the settings.
var actions = []actionInfo{
	{actForward, "Forward", [2]ebiten.Key{ebiten.KeyW, ebiten.KeyArrowUp}},
	{actBack, "Backward", [2]ebiten.Key{ebiten.KeyS, ebiten.KeyArrowDown}},
	{actLeft, "Left", [2]ebiten.Key{ebiten.KeyA, ebiten.KeyArrowLeft}},
	{actRight, "Right", [2]ebiten.Key{ebiten.KeyD, ebiten.KeyArrowRight}},
	{actFire, "Shoot", [2]ebiten.Key{ebiten.KeySpace, -1}},
	{actPickup, "Swap the weapon", [2]ebiten.Key{ebiten.KeyE, -1}},
	{actLights, "Headlights", [2]ebiten.Key{ebiten.KeyF, -1}},
	{actGunL, "Turn the gun left", [2]ebiten.Key{ebiten.KeyDigit1, -1}},
	{actGunC, "Gun forward", [2]ebiten.Key{ebiten.KeyDigit2, -1}},
	{actGunR, "Turn the gun right", [2]ebiten.Key{ebiten.KeyDigit3, -1}},
	{actChat, "Chat", [2]ebiten.Key{ebiten.KeyT, ebiten.KeyEnter}},
	{actScores, "Scores", [2]ebiten.Key{ebiten.KeyTab, -1}},
}

// bindings are the keys that differ from the usual ones, by their names. An
// empty name is no key.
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
	return actions[i].keys
}

// reserved keys cannot be given to actions.
func reserved(k ebiten.Key) bool {
	return k == ebiten.KeyEscape || k == ebiten.KeyF3 || k == ebiten.KeyF11 || k == ebiten.KeyMeta || k == ebiten.KeyMetaLeft || k == ebiten.KeyMetaRight
}

// with returns bindings where the key does the action and nothing else. The
// key -1 clears the place.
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
		}
		if keys != a.keys {
			changed[a.id] = [2]string{keyName(keys[0]), keyName(keys[1])}
		}
	}
	return changed
}

func (b bindings) held(id action) bool {
	keys := b.keys(id)
	return keys[0] >= 0 && ebiten.IsKeyPressed(keys[0]) || keys[1] >= 0 && ebiten.IsKeyPressed(keys[1])
}

func (b bindings) pressed(id action) bool {
	keys := b.keys(id)
	return keys[0] >= 0 && inpututil.IsKeyJustPressed(keys[0]) || keys[1] >= 0 && inpututil.IsKeyJustPressed(keys[1])
}
