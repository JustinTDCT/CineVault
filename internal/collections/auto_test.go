package collections

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/JustinTDCT/CineVault/internal/catalog"
	"github.com/JustinTDCT/CineVault/internal/tmdb"
)

type memStore struct {
	due   []catalog.AutoCollection
	saved map[int][]catalog.CollectionPart
	names map[int]string
}

func (m *memStore) AutoCollectionsDue(context.Context) ([]catalog.AutoCollection, error) {
	return m.due, nil
}
func (m *memStore) SaveAutoCollection(_ context.Context, a catalog.AutoCollection, _, poster, _ string, parts []catalog.CollectionPart) error {
	m.saved[a.TMDbID] = parts
	m.names[a.TMDbID] = a.Name
	return nil
}

type fakeTMDb struct{ calls int }

func (f *fakeTMDb) Collection(_ context.Context, id int) (tmdb.Collection, error) {
	f.calls++
	if id == 404 {
		return tmdb.Collection{}, errors.New("not found")
	}
	var c tmdb.Collection
	c.Name = "Alien Collection"
	c.PosterPath = "/p.jpg"
	c.Parts = append(c.Parts, struct {
		ID          int    `json:"id"`
		Title       string `json:"title"`
		Overview    string `json:"overview"`
		ReleaseDate string `json:"release_date"`
		PosterPath  string `json:"poster_path"`
		MediaType   string `json:"media_type"`
	}{ID: 348, Title: "Alien", ReleaseDate: "1979-05-25", PosterPath: "/a.jpg"},
		struct {
			ID          int    `json:"id"`
			Title       string `json:"title"`
			Overview    string `json:"overview"`
			ReleaseDate string `json:"release_date"`
			PosterPath  string `json:"poster_path"`
			MediaType   string `json:"media_type"`
		}{ID: 679, Title: "Aliens", ReleaseDate: "TBA"})
	return c, nil
}

func TestAuto(t *testing.T) {
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	store := &memStore{saved: map[int][]catalog.CollectionPart{}, names: map[int]string{}, due: []catalog.AutoCollection{
		{TMDbID: 8091, Name: "Alien - Collection"},                     // never read: read now
		{TMDbID: 9, Name: "Recent", Fetched: now.Add(-24 * time.Hour)}, // read yesterday: not again
		{TMDbID: 404, Name: "Broken"},                                  // TMDb fails: still made
	}}
	f := &fakeTMDb{}
	on := true
	a := &Auto{Store: store, TMDb: f, Enabled: func(context.Context) bool { return on }}
	n, err := a.RunOnce(context.Background(), now)
	if err != nil || n != 3 || f.calls != 2 {
		t.Fatalf("run: %d %v, %d calls", n, err, f.calls)
	}
	parts := store.saved[8091]
	if len(parts) != 2 || parts[0].PosterURL != tmdb.ImageBaseURL+"w500/a.jpg" || parts[1].ReleaseDate != "" || store.names[8091] != "Alien Collection" {
		t.Errorf("parts %+v name %q", parts, store.names[8091])
	}
	if store.saved[9] != nil || store.saved[404] != nil {
		t.Error("only a collection read now gets placeholders")
	}
	on = false
	if n, _ := a.RunOnce(context.Background(), now); n != 0 {
		t.Error("ran while turned off")
	}
}
