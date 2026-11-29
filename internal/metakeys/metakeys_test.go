package metakeys

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
)

type memSettings struct{ m map[string][]byte }

func (s *memSettings) Setting(_ context.Context, k string, v any) (bool, error) {
	b, ok := s.m[k]
	if !ok {
		return false, nil
	}
	return true, json.Unmarshal(b, v)
}
func (s *memSettings) SaveSetting(_ context.Context, k string, v any) error {
	b, err := json.Marshal(v)
	s.m[k] = b
	return err
}

func TestStore(t *testing.T) {
	builtinTMDb, builtinFanart = "built-in-tmdb-token", "built-in-fanart"
	defer func() { builtinTMDb, builtinFanart = "", "" }()
	env := map[string]string{"CINEVAULT_COMICVINE_KEY": "env-cv"}
	set := &memSettings{m: map[string][]byte{}}
	s := New(set, func(k string) string { return env[k] })
	ctx := context.Background()
	if err := s.Load(ctx); err != nil {
		t.Fatal(err)
	}
	tmdb := s.Func("tmdb")
	if tmdb() != "built-in-tmdb-token" || s.Get("comicvine") != "env-cv" || s.Get("tvdb") != "" {
		t.Fatalf("defaults: %q %q %q", tmdb(), s.Get("comicvine"), s.Get("tvdb"))
	}
	if err := s.Set(ctx, "tmdb", " my-own-tmdb-token-ABCD "); err != nil {
		t.Fatal(err)
	}
	if tmdb() != "my-own-tmdb-token-ABCD" {
		t.Errorf("your key doesn't win: %q", tmdb())
	}
	s2 := New(set, func(k string) string { return env[k] })
	_ = s2.Load(ctx)
	byID := map[string]Status{}
	for _, st := range s2.List() {
		byID[st.ID] = st
	}
	if byID["tmdb"].From != FromYours || byID["tmdb"].Hint != "ABCD" || !byID["tmdb"].HasBuiltIn ||
		byID["comicvine"].From != FromEnv || byID["fanart"].From != FromBuiltIn || byID["tvdb"].From != NotSet {
		t.Errorf("list = %+v", byID)
	}
	if err := s2.Clear(ctx, "tmdb"); err != nil || s2.Get("tmdb") != "built-in-tmdb-token" {
		t.Errorf("clear: %v, now %q", err, s2.Get("tmdb"))
	}
	if err := s2.Set(ctx, "tmdb", "two words"); !errors.Is(err, ErrBadValue) {
		t.Errorf("bad value: %v", err)
	}
	if err := s2.Set(ctx, "nope", "x"); !errors.Is(err, ErrUnknown) {
		t.Errorf("unknown: %v", err)
	}
}
