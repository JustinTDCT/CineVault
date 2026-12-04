package db

import (
	"context"
	"testing"

	"github.com/JustinTDCT/CineVault/internal/catalog"
	"github.com/JustinTDCT/CineVault/internal/scan"
)

// Library kinds (migration 0041): adult movies are films looked up with
// TMDb's adult titles and always 18+; personal and adult libraries stay out
// of Recently added, TMDb collections and the cache.
func TestIntegrationLibraryKinds(t *testing.T) {
	d := testDatabase(t)
	ctx := context.Background()
	if _, err := d.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	mk := func(name, kind string) catalog.Library {
		t.Helper()
		l, err := d.CreateLibrary(ctx, catalog.Library{Name: name, MediaType: catalog.KindMediaType(kind), Kind: kind, Paths: []string{t.TempDir()}})
		if err != nil {
			t.Fatal(err)
		}
		return l
	}
	films, adult, home := mk("Films", "movie"), mk("Adult", catalog.KindAdultMovie), mk("Home videos", catalog.KindPersonal)
	if _, err := d.CreateLibrary(ctx, catalog.Library{Name: "Bad", MediaType: "tv", Kind: catalog.KindAdultClip, Paths: []string{t.TempDir()}}); err == nil {
		t.Error("a TV library can't be an adult clip library")
	}
	libs, err := d.Libraries(ctx)
	if err != nil || len(libs) != 3 {
		t.Fatalf("libraries %v %v", libs, err)
	}
	kinds := map[string]string{}
	for _, l := range libs {
		kinds[l.Name] = l.Kind + "/" + l.MediaType
	}
	if kinds["Films"] != "movie/movie" || kinds["Adult"] != "adult_movie/movie" || kinds["Home videos"] != "personal/movie" {
		t.Fatalf("kinds %v", kinds)
	}

	add := func(lib catalog.Library, name, path string) int64 {
		t.Helper()
		id, err := d.FindOrCreateTitle(ctx, lib.ID, "movie", scan.ParsedName{Title: name, Year: 1978, SortName: name})
		if err != nil {
			t.Fatal(err)
		}
		ed, err := d.FindOrCreateEdition(ctx, id, "theatrical", 5000)
		if err != nil {
			t.Fatal(err)
		}
		nv := scan.NewVersion{Path: path, SizeBytes: 10, Fingerprint: path}
		nv.Info.DurationSeconds = 5000
		if err := d.UpsertVersion(ctx, ed, nv); err != nil {
			t.Fatal(err)
		}
		// Matched, with a TMDb collection and a US "R" certificate.
		if _, err := d.Pool.Exec(ctx, `UPDATE titles SET match_status = 'matched', tmdb_id = $2, collection_tmdb_id = 99, collection_name = 'Set',
			content_ratings = '[{"country": "US", "rating": "R"}]' WHERE id = $1`, id, id+1000); err != nil {
			t.Fatal(err)
		}
		return id
	}
	film := add(films, "Alien", "/f/Alien.mkv")
	dallas := add(adult, "Debbie Does Dallas", "/a/Debbie Does Dallas (1978).mkv")
	party := add(home, "Birthday", "/h/Birthday.mp4")

	// Adult movies are matched with TMDb's adult titles; the others aren't.
	if _, err := d.Pool.Exec(ctx, `UPDATE titles SET match_status = 'unmatched'`); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		lib   catalog.Library
		adult bool
	}{{films, false}, {adult, true}} {
		ts, err := d.TitlesToMatch(ctx, c.lib.ID)
		if err != nil || len(ts) != 1 || ts[0].Adult != c.adult {
			t.Errorf("%s to match: %+v %v", c.lib.Name, ts, err)
		}
	}
	ft, err := d.FixTitle(ctx, dallas)
	if err != nil || ft.Kind != catalog.KindAdultMovie || ft.MediaType != "movie" {
		t.Errorf("fix title %+v %v", ft, err)
	}
	if _, err := d.Pool.Exec(ctx, `UPDATE titles SET match_status = 'matched'`); err != nil {
		t.Fatal(err)
	}

	// An adult library's titles are 18+ whatever TMDb says.
	for id, want := range map[int64]string{film: "R", dallas: "18+", party: "R"} {
		if _, r, err := d.TitleGate(ctx, id, "US", false); err != nil || r != want {
			t.Errorf("title %d rated %q (%v), want %q", id, r, err, want)
		}
	}
	tt, err := d.TitlesInOrder(ctx, []int64{dallas})
	if err != nil || len(tt) != 1 || tt[0].LibraryKind != catalog.KindAdultMovie {
		t.Fatalf("title %+v %v", tt, err)
	}
	if r, from := catalog.EffectiveRating(tt[0], "US"); r != "18+" || from != catalog.RatingFromAdultLibrary {
		t.Errorf("effective rating %q from %q", r, from)
	}

	// Recently added, TMDb collections and the cache: only the film.
	recent, err := d.RecentTitles(ctx, 10, catalog.TitleFilter{})
	if err != nil || len(recent) != 1 || recent[0].ID != film {
		t.Errorf("recently added %v %v", recent, err)
	}
	items, err := d.CacheItems(ctx)
	if err != nil || len(items) != 1 {
		t.Errorf("cache items %+v %v", items, err)
	}
	due, err := d.AutoCollectionsDue(ctx)
	if err != nil || len(due) != 1 {
		t.Fatalf("collections due %+v %v", due, err)
	}

	// Each library can choose for itself: home videos shown on Home, the
	// films not. The cache still never gets the home videos.
	if films.OnHome != true || home.OnHome != false {
		t.Errorf("defaults: films %v, home videos %v", films.OnHome, home.OnHome)
	}
	if l, err := d.SetLibraryOnHome(ctx, home.ID, true); err != nil || !l.OnHome {
		t.Fatalf("on home %+v %v", l, err)
	}
	if _, err := d.SetLibraryOnHome(ctx, films.ID, false); err != nil {
		t.Fatal(err)
	}
	recent, err = d.RecentTitles(ctx, 10, catalog.TitleFilter{})
	if err != nil || len(recent) != 1 || recent[0].ID != party {
		t.Errorf("recently added after choosing %v %v", recent, err)
	}
	if items, err := d.CacheItems(ctx); err != nil || len(items) != 1 {
		t.Errorf("cache items after choosing %+v %v", items, err)
	}
}
