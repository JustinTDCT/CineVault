package server

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/JustinTDCT/CineVault/internal/catalog"
)

type fakeHome struct {
	limits []int
}

func (f *fakeHome) ContinueTitles(_ context.Context, n int, _ catalog.TitleFilter) ([]catalog.Title, error) {
	f.limits = append(f.limits, n)
	return []catalog.Title{{ID: 10, Name: "Half-watched", Editions: []catalog.Edition{}, Genres: []string{}}}, nil
}
func (f *fakeHome) RecentTitles(_ context.Context, n int, _ catalog.TitleFilter) ([]catalog.Title, error) {
	f.limits = append(f.limits, n)
	return []catalog.Title{{ID: 11, Name: "New", Editions: []catalog.Edition{}, Genres: []string{}}}, nil
}
func (f *fakeHome) SpotlightTitles(_ context.Context, _ time.Time, n int, _ catalog.TitleFilter) ([]catalog.Title, error) {
	f.limits = append(f.limits, n)
	return nil, nil
}
func (f *fakeHome) LibraryCounts(context.Context, catalog.TitleFilter) (map[int64]catalog.LibraryCount, error) {
	return map[int64]catalog.LibraryCount{1: {Titles: 3, MultiEdition: 1}, 3: {Titles: 29}}, nil
}

func homeServer() (*Server, *fakeLibraries, *fakeHome, *catalog.HomeLayout) {
	store := &fakeLibraries{libs: []catalog.Library{
		{ID: 1, Name: "Movies", MediaType: "movie", OnHome: true}, {ID: 2, Name: "Empty", MediaType: "music", OnHome: true},
		{ID: 3, Name: "Adult Clips", MediaType: "movie", Kind: "adult_clip"}}}
	home := &fakeHome{}
	var saved catalog.HomeLayout
	s := New(Options{
		Libraries: store, Home: home,
		HomeLayout: &HomeSettings{
			Get: func(context.Context) (catalog.HomeLayout, error) { return saved, nil },
			Set: func(_ context.Context, l catalog.HomeLayout) error { saved = l; return nil },
		},
		Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	return s, store, home, &saved
}

func TestHome(t *testing.T) {
	s, store, home, _ := homeServer()
	code, body := send(t, s, "GET", "/api/home", "")
	if code != 200 {
		t.Fatalf("%d %s", code, body)
	}
	var page HomePage
	if err := json.Unmarshal([]byte(body), &page); err != nil {
		t.Fatal(err)
	}
	var rows []string
	for _, r := range page.Rows {
		rows = append(rows, r.ID)
	}
	// The empty library has no row; its tile still counts it. Adult Clips
	// has Show on Home off, so no row either.
	if strings.Join(rows, " ") != "spotlight continue recent library:1 libraries" {
		t.Errorf("rows %v", rows)
	}
	if page.Rows[3].Total != 3 || page.Rows[3].LibraryID != 1 || store.lastQuery.Limit != 7 {
		t.Errorf("library row %+v, query %+v", page.Rows[3], store.lastQuery)
	}
	if page.Counts[1].MultiEdition != 1 {
		t.Errorf("counts %v", page.Counts)
	}
	if len(home.limits) != 3 || home.limits[0] != 5 || home.limits[1] != 7 {
		t.Errorf("limits %v", home.limits)
	}
}

func TestHomeLayout(t *testing.T) {
	s, _, home, saved := homeServer()
	code, body := send(t, s, "GET", "/api/settings/home", "")
	if code != 200 || !strings.Contains(body, `"label": "Movies"`) || !strings.Contains(body, `"label": "Recently added"`) {
		t.Fatalf("%d %s", code, body)
	}
	code, body = send(t, s, "PUT", "/api/settings/home", `{"rows":[{"id":"library:1","on":true},{"id":"recent","on":false},{"id":"continue","on":true}]}`)
	if code != 200 {
		t.Fatalf("%d %s", code, body)
	}
	if len(saved.Rows) != 3 || saved.Rows[0].ID != "library:1" {
		t.Errorf("saved %+v", saved)
	}
	home.limits = nil
	_, body = send(t, s, "GET", "/api/home", "")
	var page HomePage
	_ = json.Unmarshal([]byte(body), &page)
	var rows []string
	for _, r := range page.Rows {
		rows = append(rows, r.ID)
	}
	// Recently added is off and isn't read; rows missing from the saved
	// layout come back on.
	if strings.Join(rows, " ") != "spotlight library:1 continue libraries" || len(home.limits) != 2 {
		t.Errorf("rows %v, limits %v", rows, home.limits)
	}
	for _, bad := range []string{`{"rows":[{"id":"library:9","on":true}]}`, `{"rows":[{"id":"recent"},{"id":"recent"}]}`, `nope`} {
		if code, _ := send(t, s, "PUT", "/api/settings/home", bad); code != 400 {
			t.Errorf("%s: %d", bad, code)
		}
	}
}
