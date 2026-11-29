package db

import (
	"context"
	"testing"

	"github.com/JustinTDCT/CineVault/internal/catalog"
	"github.com/JustinTDCT/CineVault/internal/scan"
	"github.com/JustinTDCT/CineVault/internal/tmdb"
)

// IDs from names reach the matcher; a new ID on a wrongly matched title
// sends it back to be matched; "review" is a status.
func TestIntegrationMatchHints(t *testing.T) {
	d := testDatabase(t)
	ctx := context.Background()
	if _, err := d.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	lib, err := d.CreateLibrary(ctx, catalog.Library{Name: "Movies", MediaType: "movie", Paths: []string{t.TempDir()}})
	if err != nil {
		t.Fatal(err)
	}
	p := scan.ParsedName{Title: "Batman Begins", SortName: "batman begins", Year: 2005, IMDbID: "tt0372784"}
	id, err := d.FindOrCreateTitle(ctx, lib.ID, "movie", p)
	if err != nil {
		t.Fatal(err)
	}
	titles, err := d.TitlesToMatch(ctx, lib.ID)
	if err != nil || len(titles) != 1 || titles[0].IMDbID != "tt0372784" {
		t.Fatalf("to match %+v %v", titles, err)
	}

	// Matched (wrongly) to 999; a folder renamed with {tmdb-272} fixes it.
	if err := d.SaveMatch(ctx, id, tmdb.Movie{ID: 999, Title: "Batman Begins"}); err != nil {
		t.Fatal(err)
	}
	if titles, _ := d.TitlesToMatch(ctx, lib.ID); len(titles) != 0 {
		t.Fatalf("still to match: %+v", titles)
	}
	p.TMDbID = 272
	if again, err := d.FindOrCreateTitle(ctx, lib.ID, "movie", p); err != nil || again != id {
		t.Fatalf("found again %d %v", again, err)
	}
	titles, _ = d.TitlesToMatch(ctx, lib.ID)
	if len(titles) != 1 || titles[0].TMDbID != 272 {
		t.Fatalf("after new hint %+v", titles)
	}
	// The same hint again changes nothing once matched.
	if err := d.SaveMatch(ctx, id, tmdb.Movie{ID: 272, Title: "Batman Begins"}); err != nil {
		t.Fatal(err)
	}
	if _, err := d.FindOrCreateTitle(ctx, lib.ID, "movie", p); err != nil {
		t.Fatal(err)
	}
	if titles, _ := d.TitlesToMatch(ctx, lib.ID); len(titles) != 0 {
		t.Errorf("same hint rematched: %+v", titles)
	}

	// A locked title ignores hints.
	if _, err := d.SetTitleLocks(ctx, id, catalog.TitleLocks{Locked: true}); err != nil {
		t.Fatal(err)
	}
	p.TMDbID = 1
	if _, err := d.FindOrCreateTitle(ctx, lib.ID, "movie", p); err != nil {
		t.Fatal(err)
	}
	if titles, _ := d.TitlesToMatch(ctx, lib.ID); len(titles) != 0 {
		t.Errorf("locked title rematched: %+v", titles)
	}

	// "review" is allowed.
	other, err := d.FindOrCreateTitle(ctx, lib.ID, "movie", scan.ParsedName{Title: "Spiderman Homecomming", SortName: "s", Year: 2017})
	if err != nil {
		t.Fatal(err)
	}
	if err := d.SaveMatchFailure(ctx, other, "review", "close match: Spider-Man: Homecoming (2017)"); err != nil {
		t.Fatalf("review status: %v", err)
	}
}

func TestIntegrationRetryNotFound(t *testing.T) {
	d := testDatabase(t)
	ctx := context.Background()
	if _, err := d.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	lib, err := d.CreateLibrary(ctx, catalog.Library{Name: "Movies", MediaType: "movie", Paths: []string{t.TempDir()}})
	if err != nil {
		t.Fatal(err)
	}
	if lib.RetryNotFoundDays != 7 {
		t.Errorf("default %d", lib.RetryNotFoundDays)
	}
	old, _ := d.FindOrCreateTitle(ctx, lib.ID, "movie", scan.ParsedName{Title: "Old", SortName: "old"})
	recent, _ := d.FindOrCreateTitle(ctx, lib.ID, "movie", scan.ParsedName{Title: "Recent", SortName: "recent"})
	for _, id := range []int64{old, recent} {
		if err := d.SaveMatchFailure(ctx, id, "not_found", "no match on TMDb"); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := d.Pool.Exec(ctx, `UPDATE titles SET match_checked_at = now() - interval '8 days' WHERE id = $1`, old); err != nil {
		t.Fatal(err)
	}
	due, err := d.LibrariesDueForRetry(ctx)
	if err != nil || len(due) != 1 {
		t.Fatalf("due %+v %v", due, err)
	}
	n, err := d.RetryNotFound(ctx, lib.ID, 7)
	if err != nil || n != 1 {
		t.Fatalf("retried %d %v", n, err)
	}
	titles, _ := d.TitlesToMatch(ctx, lib.ID)
	if len(titles) != 1 || titles[0].ID != old {
		t.Errorf("to match %+v", titles)
	}
	if due, _ := d.LibrariesDueForRetry(ctx); len(due) != 0 {
		t.Errorf("still due: %+v", due)
	}
	if l, err := d.SetRetryNotFoundDays(ctx, lib.ID, 0); err != nil || l.RetryNotFoundDays != 0 {
		t.Errorf("set 0: %+v %v", l, err)
	}
}

// Changing a show's episode order clears the old order's details, keeps
// the episodes with files, and takes TheTVDB's details (and images).
func TestIntegrationEpisodeOrder(t *testing.T) {
	d := testDatabase(t)
	ctx := context.Background()
	if _, err := d.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	lib, err := d.CreateLibrary(ctx, catalog.Library{Name: "TV", MediaType: "tv", Paths: []string{t.TempDir()}})
	if err != nil {
		t.Fatal(err)
	}
	show, _ := d.FindOrCreateTitle(ctx, lib.ID, "tv", scan.ParsedName{Title: "Firefly", SortName: "firefly", TVDBID: 78874})
	ed, _ := d.FindOrCreateEdition(ctx, show, "original", 0)
	ep, err := d.FindOrCreateEpisode(ctx, show, 1, 1, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := d.UpsertVersion(ctx, ed, scan.NewVersion{Path: "/tv/Firefly/S01E01.mkv", SizeBytes: 1, Fingerprint: "f1", EpisodeID: ep}); err != nil {
		t.Fatal(err)
	}
	if err := d.SaveMatch(ctx, show, tmdb.Movie{ID: 1437, Title: "Firefly"}); err != nil {
		t.Fatal(err)
	}
	if err := d.SaveSeason(ctx, show, tmdb.Season{SeasonNumber: 1, Episodes: []tmdb.Episode{
		{ID: 1, EpisodeNumber: 1, Name: "Serenity", Overview: "aired"}, {ID: 2, EpisodeNumber: 2, Name: "The Train Job"}}}); err != nil {
		t.Fatal(err)
	}
	s, err := d.ShowForOrder(ctx, show)
	if err != nil || !s.Matched || s.TMDbID != 1437 || s.TVDBID != 78874 || s.Order != "" {
		t.Fatalf("show %+v %v", s, err)
	}
	if err := d.SetEpisodeOrder(ctx, show, "tvdb:dvd"); err != nil {
		t.Fatal(err)
	}
	// Details gone, the episode with a file kept, its season still listed.
	seasons, err := d.TitleEpisodes(ctx, show)
	if err != nil || len(seasons) != 1 || len(seasons[0].Episodes) != 1 || seasons[0].Episodes[0].Overview != "" {
		t.Fatalf("after clear %+v %v", seasons, err)
	}
	needing, err := d.ShowsNeedingEpisodes(ctx, lib.ID)
	if err != nil || len(needing) != 1 || needing[0].Order != "tvdb:dvd" || needing[0].TVDBID != 78874 {
		t.Fatalf("needing %+v %v", needing, err)
	}
	if err := d.SaveSeason(ctx, show, tmdb.Season{SeasonNumber: 1, Source: "tvdb", Episodes: []tmdb.Episode{
		{EpisodeNumber: 1, Name: "The Train Job", StillPath: "https://artworks.thetvdb.com/a.jpg"}}}); err != nil {
		t.Fatal(err)
	}
	seasons, _ = d.TitleEpisodes(ctx, show)
	if e := seasons[0].Episodes[0]; e.Name != "The Train Job" || e.StillURL != "https://artworks.thetvdb.com/a.jpg" {
		t.Errorf("tvdb episode %+v", e)
	}
	if needing, _ := d.ShowsNeedingEpisodes(ctx, lib.ID); len(needing) != 0 {
		t.Errorf("still needing %+v", needing)
	}
	// Matching another show forgets the order.
	if err := d.SaveMatch(ctx, show, tmdb.Movie{ID: 999, Title: "Other"}); err != nil {
		t.Fatal(err)
	}
	if s, _ := d.ShowForOrder(ctx, show); s.Order != "" {
		t.Errorf("order kept across shows: %+v", s)
	}
}
