// Package metakeys holds the keys this server's metadata sources use
// (decision 0004): the user's own from Settings → Metadata, else the
// environment's, else the one built into this release. Clients read a key
// at each call, so a key set in Settings applies at once.
package metakeys

import (
	"context"
	"errors"
	"strings"
	"sync"
)

// Built-in keys, set by `make release` with -ldflags -X from a file kept
// outside the repository. Development builds have none.
var (
	builtinTMDb        string
	builtinTVDB        string
	builtinComicVine   string
	builtinGoogleBooks string
	builtinFanart      string
	builtinAcoustIDApp string
)

// Service is one metadata source's key.
type Service struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	What   string `json:"what"`
	Env    string `json:"env"`
	GetURL string `json:"get_url"`
	// builtin returns the release's built-in key.
	builtin func() string
}

// Services are the keys, in the order Settings lists them.
var Services = []Service{
	{ID: "tmdb", Name: "TMDb", Env: "CINEVAULT_TMDB_TOKEN", GetURL: "https://www.themoviedb.org/settings/api",
		What: "Movies and TV shows: matching, details, cast, posters. The API Read Access Token.", builtin: func() string { return builtinTMDb }},
	{ID: "tvdb", Name: "TheTVDB", Env: "CINEVAULT_TVDB_KEY", GetURL: "https://thetvdb.com/dashboard/account/apikeys",
		What: "TV shows: DVD, absolute and other episode orders.", builtin: func() string { return builtinTVDB }},
	{ID: "tvdb_pin", Name: "TheTVDB subscriber PIN", Env: "CINEVAULT_TVDB_PIN", GetURL: "https://thetvdb.com/dashboard/account/subscription",
		What: "Only with a user-supported TheTVDB key.", builtin: func() string { return "" }},
	{ID: "comicvine", Name: "Comic Vine", Env: "CINEVAULT_COMICVINE_KEY", GetURL: "https://comicvine.gamespot.com/api/",
		What: "Comic series: matching and details.", builtin: func() string { return builtinComicVine }},
	{ID: "googlebooks", Name: "Google Books", Env: "CINEVAULT_GOOGLE_BOOKS_KEY", GetURL: "https://console.cloud.google.com/apis/library/books.googleapis.com",
		What: "Books and audiobooks Open Library doesn't have. Works without a key, with a small shared daily quota.", builtin: func() string { return builtinGoogleBooks }},
	{ID: "fanart", Name: "Fanart.tv", Env: "CINEVAULT_FANART_KEY", GetURL: "https://fanart.tv/get-an-api-key/",
		What: "Artwork: logos, clear art, disc art. Your personal key shows newer images sooner.", builtin: func() string { return builtinFanart }},
	{ID: "acoustid", Name: "AcoustID", Env: "CINEVAULT_ACOUSTID_KEY", GetURL: "https://acoustid.org/api-key",
		What:    "Songs and music videos: identifies each file by its sound, so explicit and clean marks other servers' copies carry apply to yours. Your own user key, needed from 1 January 2027.",
		builtin: func() string { return "" }},
	{ID: "acoustid_app", Name: "AcoustID application key", Env: "CINEVAULT_ACOUSTID_APP_KEY", GetURL: "https://acoustid.org/new-application",
		What: "CineVault's application key, built into releases. Only needed on a build without one.", builtin: func() string { return builtinAcoustIDApp }},
}

// Lookup finds a service by ID.
func Lookup(id string) (Service, bool) {
	for _, s := range Services {
		if s.ID == id {
			return s, true
		}
	}
	return Service{}, false
}

// Settings keeps the user's keys (the server's settings table).
type Settings interface {
	Setting(ctx context.Context, key string, v any) (bool, error)
	SaveSetting(ctx context.Context, key string, v any) error
}

const settingKey = "metadata.keys"

// Where a key comes from.
const (
	FromYours   = "yours"
	FromEnv     = "env"
	FromBuiltIn = "builtin"
	NotSet      = ""
)

// Status is a key as Settings shows it: never the key itself.
type Status struct {
	Service
	From string `json:"from"` // yours, env, builtin or ""
	Hint string `json:"hint"` // the last 4 characters of your own key
	// HasBuiltIn says this release has a key to fall back on.
	HasBuiltIn bool `json:"has_builtin"`
}

// Store holds the keys.
type Store struct {
	settings Settings
	getenv   func(string) string

	mu    sync.RWMutex
	yours map[string]string
}

// New makes a Store; call Load before using it.
func New(s Settings, getenv func(string) string) *Store {
	return &Store{settings: s, getenv: getenv, yours: map[string]string{}}
}

// Load reads the user's keys.
func (s *Store) Load(ctx context.Context) error {
	m := map[string]string{}
	if _, err := s.settings.Setting(ctx, settingKey, &m); err != nil {
		return err
	}
	s.mu.Lock()
	s.yours = m
	s.mu.Unlock()
	return nil
}

func (s *Store) from(id string) (string, string) {
	s.mu.RLock()
	v, ok := s.yours[id]
	s.mu.RUnlock()
	if ok && v != "" {
		return v, FromYours
	}
	svc, ok := Lookup(id)
	if !ok {
		return "", NotSet
	}
	if s.getenv != nil {
		if v := strings.TrimSpace(s.getenv(svc.Env)); v != "" {
			return v, FromEnv
		}
	}
	if v := svc.builtin(); v != "" {
		return v, FromBuiltIn
	}
	return "", NotSet
}

// Get is the key a source uses now.
func (s *Store) Get(id string) string { v, _ := s.from(id); return v }

// Func reads the key at call time.
func (s *Store) Func(id string) func() string { return func() string { return s.Get(id) } }

// Errors for the settings API.
var (
	ErrUnknown  = errors.New("no such key")
	ErrBadValue = errors.New("a key is one line of up to 512 characters, with no spaces")
)

// Set saves the user's own key for a service.
func (s *Store) Set(ctx context.Context, id, value string) error {
	if _, ok := Lookup(id); !ok {
		return ErrUnknown
	}
	value = strings.TrimSpace(value)
	if value == "" || len(value) > 512 || strings.ContainsAny(value, " \t\r\n") {
		return ErrBadValue
	}
	return s.update(ctx, func(m map[string]string) { m[id] = value })
}

// Clear removes the user's own key; the environment's or the built-in one
// applies again.
func (s *Store) Clear(ctx context.Context, id string) error {
	if _, ok := Lookup(id); !ok {
		return ErrUnknown
	}
	return s.update(ctx, func(m map[string]string) { delete(m, id) })
}

func (s *Store) update(ctx context.Context, change func(map[string]string)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := map[string]string{}
	for k, v := range s.yours {
		next[k] = v
	}
	change(next)
	if err := s.settings.SaveSetting(ctx, settingKey, next); err != nil {
		return err
	}
	s.yours = next
	return nil
}

// List is every service with where its key comes from.
func (s *Store) List() []Status {
	out := make([]Status, 0, len(Services))
	for _, svc := range Services {
		v, from := s.from(svc.ID)
		st := Status{Service: svc, From: from, HasBuiltIn: svc.builtin() != ""}
		if from == FromYours && len(v) >= 12 {
			st.Hint = v[len(v)-4:]
		}
		out = append(out, st)
	}
	return out
}
