package admin

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"sync"
)

const (
	maxRequest = 4 << 10
	policy     = "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self'; connect-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'"
)

type Game interface {
	State() (State, error)
	LimitRooms(n int) error
	Shut(on bool) error
	Announce(text string) error
	CloseRoom(id uint32) (found bool, err error)
	RemoveGuest(id uint32) (found bool, err error)
}

type State struct {
	Limit  int     `json:"limit"`
	Most   int     `json:"most"`
	Shut   bool    `json:"shut"`
	Rooms  []Room  `json:"rooms"`
	Guests []Guest `json:"guests"`
}

type Room struct {
	ID      uint32 `json:"id"`
	Owner   string `json:"owner"`
	Map     string `json:"map"`
	Players int    `json:"players"`
	Seats   int    `json:"seats"`
	Bots    int    `json:"bots"`
	Quick   bool   `json:"quick"`
	Playing bool   `json:"playing"`
	Locked  bool   `json:"locked"`
}

type Guest struct {
	ID      uint32 `json:"id"`
	Name    string `json:"name"`
	Address string `json:"address"`
	Room    uint32 `json:"room"`
	Ping    int64  `json:"ping"`
	Here    int64  `json:"here"`
	Away    bool   `json:"away"`
}

type Config struct {
	Game  Game
	Store *Store
	Files fs.FS
	Most  int
	From  func(*http.Request) string
	Log   *slog.Logger
}

type page struct {
	Config
	mu sync.Mutex
}

func New(cfg Config, others http.Handler) http.Handler {
	p := &page{Config: cfg}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) { http.ServeFileFS(w, r, cfg.Files, "index.html") })
	mux.HandleFunc("GET /assets/{file}", func(w http.ResponseWriter, r *http.Request) {
		http.ServeFileFS(w, r, cfg.Files, "assets/"+r.PathValue("file"))
	})
	mux.HandleFunc("GET /api/state", p.state)
	mux.HandleFunc("POST /api/limit", change(p.limit))
	mux.HandleFunc("POST /api/shut", change(p.shut))
	mux.HandleFunc("POST /api/announce", change(p.announce))
	mux.HandleFunc("POST /api/rooms/{id}/close", p.one("close a room", cfg.Game.CloseRoom))
	mux.HandleFunc("POST /api/guests/{id}/remove", p.one("remove a player", cfg.Game.RemoveGuest))

	inside := guard(http.NewCrossOriginProtection().Handler(mux))
	secret := []byte(cfg.Store.Path())
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		first, _, more := strings.Cut(strings.TrimPrefix(r.URL.Path, "/"), "/")
		switch {
		case subtle.ConstantTimeCompare([]byte(first), secret) != 1:
			others.ServeHTTP(w, r)
		case !more:
			guard(http.RedirectHandler("/"+first+"/", http.StatusTemporaryRedirect)).ServeHTTP(w, r)
		default:
			http.StripPrefix("/"+first, inside).ServeHTTP(w, r)
		}
	})
}

func guard(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		set := w.Header().Set
		set("Referrer-Policy", "no-referrer")
		set("Content-Security-Policy", policy)
		set("X-Content-Type-Options", "nosniff")
		set("X-Robots-Tag", "noindex, nofollow")
		set("Cross-Origin-Opener-Policy", "same-origin")
		set("Cross-Origin-Resource-Policy", "same-origin")
		set("Cache-Control", "no-store")
		h.ServeHTTP(w, r)
	})
}

func (p *page) state(w http.ResponseWriter, _ *http.Request) {
	s, err := p.Game.State()
	if err != nil {
		http.Error(w, err.Error(), http.StatusServiceUnavailable)
		return
	}
	s.Most = p.Most
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(s)
}

func change[T any](act func(*http.Request, T) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if kind, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); kind != "application/json" {
			http.Error(w, "JSON is expected", http.StatusUnsupportedMediaType)
			return
		}
		var body T
		in := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxRequest))
		in.DisallowUnknownFields()
		if in.Decode(&body) != nil || in.More() {
			http.Error(w, "the request is wrong", http.StatusBadRequest)
			return
		}
		answer(w, act(r, body))
	}
}

var (
	errRange = errors.New("this number is not allowed")
	errEmpty = errors.New("the text is empty")
	errGone  = errors.New("it is not here any more")
)

func answer(w http.ResponseWriter, err error) {
	switch {
	case err == nil:
		w.WriteHeader(http.StatusNoContent)
	case errors.Is(err, errRange), errors.Is(err, errEmpty):
		http.Error(w, err.Error(), http.StatusBadRequest)
	case errors.Is(err, errGone):
		http.Error(w, err.Error(), http.StatusNotFound)
	default:
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

func (p *page) done(r *http.Request, action string, err error, details ...any) error {
	log := p.Log.With("action", action, "remote", p.From(r)).With(details...)
	if err != nil {
		log.Warn("the administrator could not act", "err", err)
	} else {
		log.Info("the administrator acts")
	}
	return err
}

type limitRequest struct {
	Rooms *int `json:"rooms"`
}

func (p *page) limit(r *http.Request, body limitRequest) error {
	if body.Rooms == nil || *body.Rooms < 0 || *body.Rooms > p.Most {
		return errRange
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	err := p.Store.SaveRooms(*body.Rooms)
	if err == nil {
		err = p.Game.LimitRooms(*body.Rooms)
	}
	return p.done(r, "change the number of rooms", err, "rooms", *body.Rooms)
}

type shutRequest struct {
	Shut *bool `json:"shut"`
}

func (p *page) shut(r *http.Request, body shutRequest) error {
	if body.Shut == nil {
		return errEmpty
	}
	return p.done(r, "accept nobody new", p.Game.Shut(*body.Shut), "on", *body.Shut)
}

type announceRequest struct {
	Text string `json:"text"`
}

func (p *page) announce(r *http.Request, body announceRequest) error {
	text := strings.TrimSpace(body.Text)
	if text == "" {
		return errEmpty
	}
	return p.done(r, "announce", p.Game.Announce(text), "text", text)
}

func (p *page) one(action string, act func(uint32) (bool, error)) http.HandlerFunc {
	return change(func(r *http.Request, _ struct{}) error {
		id, err := strconv.ParseUint(r.PathValue("id"), 10, 32)
		if err != nil {
			return errRange
		}
		found, err := act(uint32(id))
		if err == nil && !found {
			err = errGone
		}
		return p.done(r, action, err, "id", id)
	})
}
