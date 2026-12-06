package server

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/JustinTDCT/CineVault/internal/catalog"
)

type fakeWatching struct {
	calls []string
	query catalog.PlayQuery
}

func (f *fakeWatching) SetWatched(_ context.Context, id int64, eps []int64, on bool) error {
	f.calls = append(f.calls, "watched "+itoaTest(id)+" "+boolText(on)+" "+itoaTest(int64(len(eps))))
	if id != 1 {
		return catalog.ErrNotFound
	}
	return nil
}
func (f *fakeWatching) SetOnWatchlist(_ context.Context, id int64, on bool) error {
	f.calls = append(f.calls, "watchlist "+itoaTest(id)+" "+boolText(on))
	return nil
}
func (f *fakeWatching) RemoveFromContinue(_ context.Context, id int64) error {
	f.calls = append(f.calls, "continue "+itoaTest(id))
	return nil
}
func (f *fakeWatching) WatchlistTitles(context.Context, int, catalog.TitleFilter) ([]catalog.Title, error) {
	return []catalog.Title{{ID: 1, Name: "Alien", OnWatchlist: true}}, nil
}
func (f *fakeWatching) Plays(_ context.Context, q catalog.PlayQuery, _ catalog.TitleFilter) ([]catalog.Play, error) {
	f.query = q
	out := make([]catalog.Play, q.Limit)
	for i := range out {
		out[i] = catalog.Play{ID: int64(i + 1), TitleName: "Alien", LastAt: time.Date(2026, 12, 6, 20, 0, 0, 0, time.UTC)}
	}
	return out, nil
}

func itoaTest(n int64) string {
	b, _ := json.Marshal(n)
	return string(b)
}
func boolText(b bool) string {
	if b {
		return "on"
	}
	return "off"
}

func TestWatchingEndpoints(t *testing.T) {
	fw := &fakeWatching{}
	s := New(Options{Libraries: &fakeLibraries{}, Watching: fw})
	h := s.Handler()
	do := func(method, path, body string) (int, string) {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code, w.Body.String()
	}
	// Each change answers with the title as it is now.
	if code, body := do("PUT", "/api/titles/1/watched", `{"watched": true}`); code != 200 || !strings.Contains(body, `"name": "Alien"`) {
		t.Errorf("watched: %d %s", code, body)
	}
	if code, _ := do("PUT", "/api/titles/1/watched", `{"watched": false, "episode_ids": [4, 5]}`); code != 200 {
		t.Errorf("episodes: %d", code)
	}
	if code, _ := do("PUT", "/api/titles/1/watched", `{}`); code != 400 {
		t.Errorf("no watched: %d", code)
	}
	if code, _ := do("PUT", "/api/titles/2/watched", `{"watched": true}`); code != 404 {
		t.Errorf("unknown title: %d", code)
	}
	if code, _ := do("PUT", "/api/titles/1/watchlist", `{"on": true}`); code != 200 {
		t.Errorf("watchlist: %d", code)
	}
	if code, _ := do("DELETE", "/api/titles/1/continue", ``); code != 200 {
		t.Errorf("continue: %d", code)
	}
	want := []string{"watched 1 on 0", "watched 1 off 2", "watched 2 on 0", "watchlist 1 on", "continue 1"}
	if strings.Join(fw.calls, "|") != strings.Join(want, "|") {
		t.Errorf("calls %v", fw.calls)
	}

	// History: everyone's with accounts off (all admin); a full page has a
	// next page; a bad "before" is refused.
	code, body := do("GET", "/api/me/plays?everyone=1&limit=2", "")
	var page PlaysPage
	if code != 200 || json.Unmarshal([]byte(body), &page) != nil || !page.Everyone || len(page.Plays) != 2 || page.Next == "" {
		t.Errorf("plays: %d %s", code, body)
	}
	do("GET", "/api/titles/1/plays?before="+page.Next, "")
	if fw.query.TitleID != 1 || fw.query.Before.IsZero() || fw.query.Limit != 50 {
		t.Errorf("title plays query %+v", fw.query)
	}
	if code, _ := do("GET", "/api/me/plays?before=yesterday", ""); code != 400 {
		t.Errorf("bad before: %d", code)
	}
	if code, body := do("GET", "/api/me/watchlist", ""); code != 200 || !strings.Contains(body, `"on_watchlist": true`) {
		t.Errorf("watchlist page: %d %s", code, body)
	}

	// Without a store: unavailable, not a crash.
	off := New(Options{Libraries: &fakeLibraries{}}).Handler()
	w := httptest.NewRecorder()
	off.ServeHTTP(w, httptest.NewRequest("PUT", "/api/titles/1/watched", strings.NewReader(`{"watched": true}`)))
	if w.Code != 503 {
		t.Errorf("no store: %d", w.Code)
	}
}

// Only admins and the owner see everyone's plays.
func TestPlayHistoryIsOwnForMembers(t *testing.T) {
	as := func(u catalog.User) bool {
		r := httptest.NewRequest("GET", "/api/me/plays", nil)
		return isAdmin(r.WithContext(context.WithValue(r.Context(), whoKey{}, &who{profile: &u})))
	}
	if as(catalog.User{Kind: catalog.UserMember}) || as(catalog.User{Kind: catalog.UserChild}) || as(catalog.User{Kind: catalog.UserGuest}) {
		t.Error("someone not an admin sees everyone's plays")
	}
	if !as(catalog.User{Kind: catalog.UserMember, IsAdmin: true}) || !as(catalog.User{Kind: catalog.UserOwner}) {
		t.Error("an admin or the owner can't see everyone's plays")
	}
}
