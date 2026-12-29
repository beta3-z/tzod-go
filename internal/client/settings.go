package client

import (
	"encoding/json/v2"
	"slices"
)

// settings are kept between launches.
type settings struct {
	Lang       string `json:"lang"`
	Nick       string `json:"nick"`
	Skin       string `json:"skin"`
	Class      string `json:"class"`
	Volume     int    `json:"volume"` // percent
	Music      int    `json:"music"`
	Arcade     bool   `json:"arcade"` // keys choose the direction on the screen
	FullScreen bool   `json:"fullScreen"`
	Address    string `json:"address"`

	Map        string `json:"map"`
	Bots       int    `json:"bots"`
	Difficulty int    `json:"difficulty"`
	Frags      int    `json:"frags"`
	Minutes    int    `json:"minutes"`
	Night      bool   `json:"night"`
}

func defaultSettings() settings {
	return settings{
		Lang: "en", Nick: "Player", Skin: "blue", Class: "default", Volume: 80, Music: 40, Address: "localhost:8080",
		Map: "dm2", Bots: 3, Difficulty: 1, Frags: 20, Minutes: 10,
	}
}

// loadSettings returns the defaults for everything that is not saved.
func loadSettings() (settings, error) {
	s := defaultSettings()
	data, err := readSettings()
	if err != nil || data == nil {
		return s, err
	}
	if err := json.Unmarshal(data, &s); err != nil {
		return defaultSettings(), err
	}
	if !slices.Contains(languages, s.Lang) {
		s.Lang = languages[0]
	}
	return s, nil
}

func (s settings) save() error {
	data, err := json.Marshal(s)
	if err != nil {
		return err
	}
	return writeSettings(data)
}
