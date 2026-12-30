package client

import (
	"strings"
	"testing"
)

func withStars(n int) settings {
	s := defaultSettings()
	s.Stars = map[string]int{"tier/map": n}
	return s
}

func TestBrokenSettingsComeFromTheBackup(t *testing.T) {
	for name, broken := range map[string]string{
		"cut": `{"nick":"Pla`, "empty": "", "zeros": strings.Repeat("\x00", 300), "another type": `{"stars":[1]}`, "null": "null",
	} {
		t.Run(name, func(t *testing.T) {
			newHand(t)
			for n := range 3 {
				if err := withStars(n + 1).save(); err != nil {
					t.Fatal(err)
				}
			}
			if err := writeStored(settingsNow, []byte(broken)); err != nil {
				t.Fatal(err)
			}
			s, err := loadSettings()
			if err == nil || s.Stars["tier/map"] != 2 {
				t.Fatalf("stars %v, error %v", s.Stars, err)
			}
			if kept := must(readStored(settingsBroken)); string(kept) != broken {
				t.Errorf("kept %q", kept)
			}
			s.Volume = 1
			if err := s.save(); err != nil {
				t.Fatal(err)
			}
			if again := must(loadSettings()); again.Volume != 1 || again.Stars["tier/map"] != 2 {
				t.Errorf("after the repair: %+v", again)
			}
			if backup := must(parseSettings(must(readStored(settingsBackup)))); backup.Stars["tier/map"] != 2 {
				t.Errorf("a broken file is in the backup: %+v", backup)
			}
		})
	}
}

func TestLostSettingsComeFromTheBackup(t *testing.T) {
	newHand(t)
	if s := must(loadSettings()); len(s.Roster) != s.Bots || s.Stars != nil {
		t.Errorf("the first start: %+v", s)
	}
	if err := writeStored(settingsBackup, []byte(`{"stars":{"tier/map":3}}`)); err != nil {
		t.Fatal(err)
	}
	if s := must(loadSettings()); s.Stars["tier/map"] != 3 {
		t.Errorf("stars %v", s.Stars)
	}
}

func TestSameSettingsKeepTheBackup(t *testing.T) {
	newHand(t)
	for _, n := range []int{1, 2, 2, 2} {
		if err := withStars(n).save(); err != nil {
			t.Fatal(err)
		}
	}
	if s := must(parseSettings(must(readStored(settingsBackup)))); s.Stars["tier/map"] != 1 {
		t.Errorf("the backup has stars %v", s.Stars)
	}
}
