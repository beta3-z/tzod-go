package client

import (
	"bytes"
	"encoding/json/v2"
	"errors"
	"fmt"
	"slices"

	"tzod/internal/server"
	"tzod/internal/sim"
)

type settings struct {
	Lang       string `json:"lang"`
	Theme      string `json:"theme"`
	Nick       string `json:"nick"`
	Skin       string `json:"skin"`
	Class      string `json:"class"`
	Volume     int    `json:"volume"`
	Music      int    `json:"music"`
	Arcade     bool   `json:"arcade"`
	FullScreen bool   `json:"fullScreen"`
	Address    string `json:"address"`

	Map        string `json:"map"`
	Bots       int    `json:"bots"`
	Difficulty int    `json:"difficulty"`
	Frags      int    `json:"frags"`
	Minutes    int    `json:"minutes"`
	Night      bool   `json:"night"`

	Team    int            `json:"team"`
	Roster  []server.Bot   `json:"roster"`
	AimKeys bool           `json:"aimKeys"`
	Look    int            `json:"look"`
	Keys    bindings       `json:"keys"`
	Names   bool           `json:"names"`
	Light   int            `json:"light"`
	Relief  bool           `json:"relief"`
	Detail  bool           `json:"detail"`
	Stars   map[string]int `json:"stars"`
	Recent  []string       `json:"recent"`
}

type fullScreen struct{ seen, wanted bool }

func (f *fullScreen) step(now, toggle bool) (chosen bool) {
	moved := now != f.seen
	f.seen = now
	switch {
	case moved && now != f.wanted:
		f.wanted = now
	case toggle:
		f.wanted = !now
	default:
		return false
	}
	return true
}

func defaultSettings() settings {
	return settings{
		Lang: "en", Theme: usualTheme, Nick: "Player", Skin: "blue", Class: "default", Volume: 80, Music: 40, Address: "localhost:8080",
		Map: "dm2", Bots: 3, Difficulty: 1, Frags: 20, Minutes: 10, Look: usualLook, Light: softLight, Relief: true, Detail: true,
	}
}

const (
	settingsNow    = "settings"
	settingsBackup = "settings.backup"
	settingsBroken = "settings.broken"
)

func loadSettings() (settings, error) {
	var problems error
	for _, name := range []string{settingsNow, settingsBackup} {
		data, err := readStored(name)
		if err == nil && data == nil {
			continue
		}
		if err == nil {
			var s settings
			if s, err = parseSettings(data); err == nil {
				return s, problems
			}
			if name == settingsNow {
				err = errors.Join(err, writeStored(settingsBroken, data))
			}
		}
		problems = errors.Join(problems, fmt.Errorf("%s: %w", name, err))
	}
	s := defaultSettings()
	s.Roster = server.UsualBots(s.Bots, sim.Difficulty(s.Difficulty))
	return s, problems
}

func parseSettings(data []byte) (settings, error) {
	usual := defaultSettings()
	read := &usual
	if err := json.Unmarshal(data, &read); err != nil {
		return settings{}, err
	}
	if read == nil {
		return settings{}, errors.New("no settings in the file")
	}
	s := *read
	if !slices.Contains(languages, s.Lang) {
		s.Lang = languages[0]
	}
	if !knownTheme(s.Theme) {
		s.Theme = usualTheme
	}
	s.Difficulty, s.Team = max(0, min(2, s.Difficulty)), max(0, min(sim.MaxTeam, s.Team))
	s.Look = max(0, min(100, s.Look))
	if s.Roster == nil {
		s.Roster = server.UsualBots(max(0, min(maxBots, s.Bots)), sim.Difficulty(s.Difficulty))
	}
	s.Roster = s.Roster[:min(len(s.Roster), maxBots)]
	return s, nil
}

func (s settings) save() error {
	data, err := json.Marshal(s)
	if err != nil {
		return err
	}
	old, err := readStored(settingsNow)
	if err == nil && bytes.Equal(old, data) {
		return nil
	}
	if _, broken := parseSettings(old); err == nil && broken == nil {
		if err := writeStored(settingsBackup, old); err != nil {
			return err
		}
	}
	return writeStored(settingsNow, data)
}
