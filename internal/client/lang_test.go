package client

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// TestEverythingIsTranslated looks for texts of the interface in the code.
func TestEverythingIsTranslated(t *testing.T) {
	texts := regexp.MustCompile(`(?:\btrf?\(|label: |title: |\.title = |(?:wall|turret|item)Class\("[a-z_]+", |\{act[A-Za-z]+, )("(?:[^"\\]|\\.)*")`)
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	used := map[string]bool{}
	for _, file := range files {
		if file == "lang.go" || strings.HasSuffix(file, "_test.go") {
			continue
		}
		code, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range texts.FindAllSubmatch(code, -1) {
			text, err := strconv.Unquote(string(m[1]))
			if err != nil {
				t.Fatal(err)
			}
			used[text] = true
			if russian[text] == "" {
				t.Errorf("%s: %q is not translated", file, text)
			}
		}
	}
	if len(used) < 50 {
		t.Errorf("only %d texts found, the search is broken", len(used))
	}
	verbs := regexp.MustCompile(`%[a-z]`)
	for en, ru := range russian {
		if !slices.Equal(verbs.FindAllString(en, -1), verbs.FindAllString(ru, -1)) {
			t.Errorf("%q and %q have different parameters", en, ru)
		}
	}
}

func TestLanguages(t *testing.T) {
	a := &assets{}
	for lang, want := range map[string]string{"": "Settings", "en": "Settings", "ru": "Настройки", "xx": "Settings"} {
		if a.lang = lang; a.tr("Settings") != want {
			t.Errorf("language %q: %q", lang, a.tr("Settings"))
		}
	}
	a.lang = "ru"
	if got, want := a.trf("%s destroyed %s", "A", "Map"), "A уничтожил Map"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	if s := defaultSettings(); s.Lang != "en" || s.Arcade {
		t.Error("the defaults are not English and steering by tank")
	}
	for _, l := range languages {
		if languageNames[l] == "" {
			t.Errorf("language %q has no name", l)
		}
	}
}
