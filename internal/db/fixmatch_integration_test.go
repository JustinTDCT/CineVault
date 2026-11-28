package db

import (
	"context"
	"errors"
	"testing"

	"github.com/JustinTDCT/CineVault/internal/catalog"
	"github.com/JustinTDCT/CineVault/internal/match"
	"github.com/JustinTDCT/CineVault/internal/scan"
	"github.com/JustinTDCT/CineVault/internal/tmdb"
)

// Fix Match: matching a movie to another TMDb ID brings that movie's year,
// starts the cache state over and drops the cache's placeholder editions;
// FixTitle reads the title with its present match.
func TestIntegrationFixMatch(t *testing.T) {
	d := testDatabase(t)
	ctx := context.Background()
	if _, err := d.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	lib, err := d.CreateLibrary(ctx, catalog.Library{Name: "Movies", MediaType: "movie", Paths: []string{t.TempDir()}})
	if err != nil {
		t.Fatal(err)
	}
	id, err := d.FindOrCreateTitle(ctx, lib.ID, "movie", scan.ParsedName{Title: "Aliens", SortName: "aliens"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.FindOrCreateEdition(ctx, id, "theatrical", 0); err != nil {
		t.Fatal(err)
	}
	if _, err := d.FixTitle(ctx, id+100); !errors.Is(err, match.ErrNoTitle) {
		t.Errorf("no title: %v", err)
	}
	ft, err := d.FixTitle(ctx, id)
	if err != nil || ft.MatchID != "" || ft.Name != "Aliens" || ft.MediaType != "movie" || ft.Locked {
		t.Fatalf("unmatched: %+v %v", ft, err)
	}

	// The wrong match first (the 1991 series), with a cache placeholder.
	if err := d.SaveMatch(ctx, id, tmdb.Movie{ID: 99, Title: "Aliens", ReleaseDate: "1991-01-01"}); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Pool.Exec(ctx, `UPDATE titles SET cache_state = 'cached', cache_version = 3 WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Pool.Exec(ctx, `INSERT INTO editions (title_id, edition_type_id, from_cache, cache_status) VALUES ($1, 'directors_cut', true, 'published')`, id); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Pool.Exec(ctx, `UPDATE editions SET cache_status = 'published', cache_runtime_min = 137 WHERE title_id = $1 AND edition_type_id = 'theatrical'`, id); err != nil {
		t.Fatal(err)
	}
	if ft, _ := d.FixTitle(ctx, id); ft.MatchID != "99" {
		t.Errorf("match ID: %+v", ft)
	}
	state := func() (year int, cache string, version, editions int, cached int) {
		t.Helper()
		if err := d.Pool.QueryRow(ctx, `
			SELECT COALESCE(t.year, 0), t.cache_state, t.cache_version,
			       (SELECT count(*) FROM editions e WHERE e.title_id = t.id),
			       (SELECT count(*) FROM editions e WHERE e.title_id = t.id AND e.cache_status IS NOT NULL)
			FROM titles t WHERE t.id = $1`, id).Scan(&year, &cache, &version, &editions, &cached); err != nil {
			t.Fatal(err)
		}
		return
	}
	// The same ID again changes nothing about the cache.
	if err := d.SaveMatch(ctx, id, tmdb.Movie{ID: 99, Title: "Aliens", ReleaseDate: "1991-01-01"}); err != nil {
		t.Fatal(err)
	}
	if y, c, v, e, cached := state(); y != 1991 || c != "cached" || v != 3 || e != 2 || cached != 2 {
		t.Errorf("same match: %d %s %d %d %d", y, c, v, e, cached)
	}

	// Fixed by hand to the 1986 film.
	if err := d.SaveMatch(ctx, id, tmdb.Movie{ID: 679, Title: "Aliens", ReleaseDate: "1986-07-18"}); err != nil {
		t.Fatal(err)
	}
	if y, c, v, e, cached := state(); y != 1986 || c != "none" || v != 0 || e != 1 || cached != 0 {
		t.Errorf("fixed: year %d cache %s v%d editions %d with cache data %d", y, c, v, e, cached)
	}

	// A locked year stays, and a locked title reads as locked.
	if _, err := d.SetTitleLocks(ctx, id, catalog.TitleLocks{Fields: []string{"year"}}); err != nil {
		t.Fatal(err)
	}
	if err := d.SaveMatch(ctx, id, tmdb.Movie{ID: 99, Title: "Aliens", ReleaseDate: "1991-01-01"}); err != nil {
		t.Fatal(err)
	}
	if y, _, _, _, _ := state(); y != 1986 {
		t.Errorf("locked year changed to %d", y)
	}
	if _, err := d.SetTitleLocks(ctx, id, catalog.TitleLocks{Locked: true}); err != nil {
		t.Fatal(err)
	}
	if ft, _ := d.FixTitle(ctx, id); !ft.Locked {
		t.Errorf("not locked: %+v", ft)
	}
	if one, err := d.Title(ctx, id); err != nil || one.TMDbID != 99 || len(one.Editions) != 1 || !one.Locked {
		t.Errorf("one title: %+v %v", one, err)
	}
	if _, err := d.Title(ctx, id+100); !errors.Is(err, catalog.ErrNotFound) {
		t.Errorf("no title: %v", err)
	}
}
