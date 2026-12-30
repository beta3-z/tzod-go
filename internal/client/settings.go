package client

import (
	"encoding/json/v2"
	"slices"

	"tzod/internal/server"
	"tzod/internal/sim"
)

type settings struct {
	Lang       string `json:"lang"`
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
	Keys    bindings       `json:"keys"`
	Names   bool           `json:"names"`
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
		Lang: "en", Nick: "Player", Skin: "blue", Class: "default", Volume: 80, Music: 40, Address: "localhost:8080",
		Map: "dm2", Bots: 3, Difficulty: 1, Frags: 20, Minutes: 10, Names: true,
	}
}

func loadSettings() (settings, error) {
	s := defaultSettings()
	data, err := readSettings()
	if err != nil || data == nil {
		s.Roster = server.UsualBots(s.Bots, sim.Difficulty(s.Difficulty))
		return s, err
	}
	if err := json.Unmarshal(data, &s); err != nil {
		return defaultSettings(), err
	}
	if !slices.Contains(languages, s.Lang) {
		s.Lang = languages[0]
	}
	s.Difficulty, s.Team = max(0, min(2, s.Difficulty)), max(0, min(sim.MaxTeam, s.Team))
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
	return writeSettings(data)
}
