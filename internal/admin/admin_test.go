package admin

import (
	"bytes"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"testing/fstest"
	"uuid"
)

type fakeGame struct {
	state State
	calls []any
	fail  error
}

func (g *fakeGame) did(what ...any) error {
	g.calls = append(g.calls, what...)
	return g.fail
}
func (g *fakeGame) State() (State, error)      { return g.state, g.fail }
func (g *fakeGame) LimitRooms(n int) error     { return g.did("limit", n) }
func (g *fakeGame) Shut(on bool) error         { return g.did("shut", on) }
func (g *fakeGame) Announce(text string) error { return g.did("announce", text) }
func (g *fakeGame) CloseRoom(id uint32) (bool, error) {
	return id == 7, g.did("close", id)
}
func (g *fakeGame) RemoveGuest(id uint32) (bool, error) {
	return id == 7, g.did("remove", id)
}

type desk struct {
	t     *testing.T
	game  *fakeGame
	store *Store
	log   *bytes.Buffer
	page  http.Handler
}

var quiet = slog.New(slog.DiscardHandler)

func newDesk(t *testing.T) *desk {
	t.Helper()
	store, err := OpenStore(t.TempDir(), quiet)
	if err != nil {
		t.Fatal(err)
	}
	d := &desk{t: t, game: &fakeGame{}, store: store, log: &bytes.Buffer{}}
	d.page = New(Config{
		Game: d.game, Store: store, Most: 50, Log: slog.New(slog.NewTextHandler(d.log, nil)),
		From:  func(*http.Request) string { return "9.8.7.6" },
		Files: fstest.MapFS{"index.html": {Data: []byte("the page")}, "assets/a.js": {Data: []byte("the code")}, "secret.txt": {Data: []byte("no")}},
	}, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) }))
	return d
}

func (d *desk) ask(method, path, body string, headers ...string) *httptest.ResponseRecorder {
	d.t.Helper()
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	if method == http.MethodPost {
		r.Header.Set("Content-Type", "application/json")
	}
	for i := 0; i < len(headers); i += 2 {
		r.Header.Set(headers[i], headers[i+1])
	}
	w := httptest.NewRecorder()
	d.page.ServeHTTP(w, r)
	return w
}

func (d *desk) in(path string) string { return "/" + d.store.Path() + "/" + path }

func TestPageIsOnlyAtItsPath(t *testing.T) {
	d := newDesk(t)
	d.game.state = State{Guests: []Guest{{Address: "1.2.3.4"}}}
	want := d.ask("GET", "/nothing", "")
	other := uuid.NewV4().String()
	for _, path := range []string{
		"/", "/admin/", "/api/state", "/index.html", "/assets/a.js", "/" + other + "/", "/" + other + "/api/state",
		"/" + strings.ToUpper(d.store.Path()) + "/", "/" + d.store.Path()[:35] + "/", "/" + d.store.Path() + "0/", "/x" + d.in(""),
	} {
		got := d.ask("GET", path, "")
		if got.Code != want.Code || got.Body.String() != want.Body.String() || !reflect.DeepEqual(got.Header(), want.Header()) {
			t.Errorf("%s: %d %q %v", path, got.Code, got.Body, got.Header())
		}
		if got := d.ask("POST", path+"api/shut", `{"shut":true}`); got.Code != http.StatusNotFound {
			t.Errorf("%s: %d", path, got.Code)
		}
	}
	if len(d.game.calls) != 0 {
		t.Errorf("calls %v", d.game.calls)
	}
	for path, text := range map[string]string{"": "the page", "assets/a.js": "the code"} {
		if got := d.ask("GET", d.in(path), ""); got.Code != http.StatusOK || got.Body.String() != text {
			t.Errorf("%q: %d %q", path, got.Code, got.Body)
		}
	}
	for _, path := range []string{"secret.txt", "assets/", "assets", "api/", "assets/..%2fsecret.txt"} {
		if got := d.ask("GET", d.in(path), ""); got.Code == http.StatusOK {
			t.Errorf("%q: %d %q", path, got.Code, got.Body)
		}
	}
	if got := d.ask("GET", strings.TrimSuffix(d.in(""), "/"), ""); got.Code != http.StatusTemporaryRedirect || got.Header().Get("Location") != d.in("") {
		t.Errorf("%d %v", got.Code, got.Header())
	}
}

func TestPathDoesNotLeaveThePage(t *testing.T) {
	d := newDesk(t)
	for _, path := range []string{"", "api/state", "assets/a.js", "nothing"} {
		h := d.ask("GET", d.in(path), "").Header()
		for name, want := range map[string]string{
			"Referrer-Policy": "no-referrer", "Cache-Control": "no-store", "X-Robots-Tag": "noindex, nofollow", "X-Content-Type-Options": "nosniff",
		} {
			if h.Get(name) != want {
				t.Errorf("%q: %s is %q", path, name, h.Get(name))
			}
		}
		if csp := h.Get("Content-Security-Policy"); !strings.Contains(csp, "default-src 'none'") || !strings.Contains(csp, "frame-ancestors 'none'") || strings.Contains(csp, "unsafe") {
			t.Errorf("%q: %q", path, csp)
		}
	}
	d.ask("POST", d.in("api/shut"), `{"shut":true}`)
	if d.log.Len() == 0 || strings.Contains(d.log.String(), d.store.Path()) {
		t.Errorf("log %q", d.log)
	}
}

func TestActions(t *testing.T) {
	for _, c := range []struct {
		path, body string
		status     int
		calls      []any
	}{
		{"api/limit", `{"rooms":12}`, 204, []any{"limit", 12}},
		{"api/limit", `{"rooms":0}`, 204, []any{"limit", 0}},
		{"api/limit", `{"rooms":50}`, 204, []any{"limit", 50}},
		{"api/limit", `{"rooms":51}`, 400, nil},
		{"api/limit", `{"rooms":-1}`, 400, nil},
		{"api/limit", `{"rooms":1.5}`, 400, nil},
		{"api/limit", `{"rooms":99999999999999999999}`, 400, nil},
		{"api/limit", `{}`, 400, nil},
		{"api/limit", `{"rooms":1,"more":2}`, 400, nil},
		{"api/limit", `{"rooms":1}{"rooms":2}`, 400, nil},
		{"api/limit", `null`, 400, nil},
		{"api/limit", ``, 400, nil},
		{"api/shut", `{"shut":true}`, 204, []any{"shut", true}},
		{"api/shut", `{"shut":false}`, 204, []any{"shut", false}},
		{"api/shut", `{}`, 400, nil},
		{"api/announce", `{"text":" Привет "}`, 204, []any{"announce", "Привет"}},
		{"api/announce", `{"text":"  "}`, 400, nil},
		{"api/announce", `{"text":"` + strings.Repeat("x", maxRequest) + `"}`, 400, nil},
		{"api/rooms/7/close", `{}`, 204, []any{"close", uint32(7)}},
		{"api/rooms/8/close", `{}`, 404, []any{"close", uint32(8)}},
		{"api/rooms/4294967303/close", `{}`, 400, nil},
		{"api/rooms/-7/close", `{}`, 400, nil},
		{"api/guests/7/remove", `{}`, 204, []any{"remove", uint32(7)}},
		{"api/guests/8/remove", `{}`, 404, []any{"remove", uint32(8)}},
		{"api/guests/x/remove", `{}`, 400, nil},
	} {
		d := newDesk(t)
		if got := d.ask("POST", d.in(c.path), c.body); got.Code != c.status || !reflect.DeepEqual(d.game.calls, c.calls) {
			t.Errorf("%s %.60s: %d %q, calls %v", c.path, c.body, got.Code, got.Body, d.game.calls)
		}
		if logged := d.log.Len() > 0; logged != (c.calls != nil) || logged && !strings.Contains(d.log.String(), "9.8.7.6") {
			t.Errorf("%s: log %q", c.path, d.log)
		}
	}
}

func TestOtherSitesCannotAct(t *testing.T) {
	d := newDesk(t)
	for _, headers := range [][]string{
		{"Sec-Fetch-Site", "cross-site"}, {"Sec-Fetch-Site", "same-site"}, {"Origin", "https://evil.example"},
		{"Content-Type", "text/plain"}, {"Content-Type", "application/x-www-form-urlencoded"}, {"Content-Type", ""},
	} {
		for _, path := range []string{"api/shut", "api/rooms/7/close"} {
			if got := d.ask("POST", d.in(path), `{"shut":true}`, headers...); got.Code < 400 {
				t.Errorf("%v %s: %d", headers, path, got.Code)
			}
		}
		if len(d.game.calls) != 0 {
			t.Errorf("%v: calls %v", headers, d.game.calls)
			d.game.calls = nil
		}
	}
	if got := d.ask("GET", d.in("api/shut"), ""); got.Code != http.StatusMethodNotAllowed {
		t.Errorf("GET: %d", got.Code)
	}
	if got := d.ask("POST", d.in("api/shut"), `{"shut":true}`, "Sec-Fetch-Site", "same-origin", "Content-Type", "application/json; charset=utf-8"); got.Code != http.StatusNoContent {
		t.Errorf("the page itself: %d", got.Code)
	}
}

func TestState(t *testing.T) {
	d := newDesk(t)
	d.game.state = State{Limit: 10, Shut: true, Rooms: []Room{{ID: 7, Owner: "Ы #0001"}}, Guests: []Guest{{ID: 1, Address: "1.2.3.4", Ping: 40}}}
	got := d.ask("GET", d.in("api/state"), "")
	want := `{"limit":10,"most":50,"shut":true,"rooms":[{"id":7,"owner":"Ы #0001","map":"","players":0,"seats":0,"bots":0,"quick":false,"playing":false,"locked":false}],"guests":[{"id":1,"name":"","address":"1.2.3.4","room":0,"ping":40,"here":0,"away":false}]}`
	if got.Code != http.StatusOK || strings.TrimSpace(got.Body.String()) != want || got.Header().Get("Content-Type") != "application/json" {
		t.Errorf("%d %s", got.Code, got.Body)
	}
	d.game.fail = errors.New("the lobby does not run")
	if got := d.ask("GET", d.in("api/state"), ""); got.Code != http.StatusServiceUnavailable {
		t.Errorf("%d %s", got.Code, got.Body)
	}
	if got := d.ask("POST", d.in("api/shut"), `{"shut":true}`); got.Code != http.StatusInternalServerError {
		t.Errorf("%d %s", got.Code, got.Body)
	}
}

func TestPathIsKept(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "state")
	log := &bytes.Buffer{}
	open := func() string {
		t.Helper()
		log.Reset()
		s, err := OpenStore(dir, slog.New(slog.NewTextHandler(log, nil)))
		if err != nil {
			t.Fatal(err)
		}
		return s.Path()
	}
	first := open()
	if id, err := uuid.Parse(first); err != nil || id[6]>>4 != 4 {
		t.Errorf("path %q, %v", first, err)
	}
	if log.Len() == 0 || strings.Contains(log.String(), first) {
		t.Errorf("log of a new path: %q", log)
	}
	log.Reset()
	if again := open(); again != first || log.Len() != 0 {
		t.Errorf("path %q after %q, log %q", again, first, log)
	}
	file := filepath.Join(dir, pathFile)
	if runtime.GOOS != "windows" {
		os.Chmod(file, 0o644)
		open()
		if info, err := os.Stat(file); err != nil || info.Mode().Perm() != 0o600 {
			t.Errorf("%v, %v", info.Mode(), err)
		}
	}
	os.Remove(file)
	if other := open(); other == first {
		t.Error("the path is the same after its file is deleted")
	}
	for _, bad := range []string{"", "admin", "00000000-0000-0000-0000-000000000000", strings.ToUpper(first), first + first} {
		os.WriteFile(file, []byte(bad), 0o600)
		if s, err := OpenStore(dir, quiet); err == nil {
			t.Errorf("path %q is accepted as %q", bad, s.Path())
		}
	}
}

func TestNumberOfRoomsIsKept(t *testing.T) {
	d := newDesk(t)
	kept := func(want int) {
		t.Helper()
		s, err := OpenStore(d.store.dir, quiet)
		if err != nil {
			t.Fatal(err)
		}
		if n, err := s.Rooms(10, 50); n != want || err != nil {
			t.Errorf("got %d, %v, want %d", n, err, want)
		}
	}
	kept(10)
	d.ask("POST", d.in("api/limit"), `{"rooms":0}`)
	kept(0)
	d.ask("POST", d.in("api/limit"), `{"rooms":33}`)
	kept(33)
	file := filepath.Join(d.store.dir, settingsFile)
	os.WriteFile(file, []byte(`{"rooms":1000}`), 0o600)
	kept(50)
	os.WriteFile(file, []byte(`{"rooms":-3}`), 0o600)
	kept(0)
	os.WriteFile(file, []byte(`{"roo`), 0o600)
	if n, err := d.store.Rooms(10, 50); n != 10 || err == nil {
		t.Errorf("got %d, %v from a broken file", n, err)
	}
	if left, _ := filepath.Glob(filepath.Join(d.store.dir, "*.*.*")); len(left) != 0 {
		t.Errorf("files %v are left", left)
	}
	d.game.calls = nil
	d.store.dir = filepath.Join(d.store.dir, "nowhere")
	if got := d.ask("POST", d.in("api/limit"), `{"rooms":20}`); got.Code != http.StatusInternalServerError || len(d.game.calls) != 0 {
		t.Errorf("%d, calls %v though the number is not saved", got.Code, d.game.calls)
	}
}
