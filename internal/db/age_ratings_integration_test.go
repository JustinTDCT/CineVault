package db

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/JustinTDCT/CineVault/internal/catalog"
	"github.com/JustinTDCT/CineVault/internal/match"
	"github.com/JustinTDCT/CineVault/internal/scan"
)

// Age ratings for every library (migration 0028): explicit and clean files,
// ages inside files, metadata sources, the cache, a library's fallback and
// hand ratings, in that order of trust; the SQL and Go agree on each title,
// and limits hide what they should.
func TestIntegrationAgeRatingsAllMedia(t *testing.T) {
	d := testDatabase(t)
	ctx := context.Background()
	if _, err := d.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { catalog.SetExplicitAge(catalog.DefaultExplicitAge) })
	files := func(names ...string) string {
		dir := t.TempDir()
		for _, n := range names {
			p := filepath.Join(dir, n)
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, []byte(n), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		return dir
	}
	scanned := func(name, kind string, dir string) catalog.Library {
		lib, err := d.CreateLibrary(ctx, catalog.Library{Name: name, MediaType: kind, Paths: []string{dir}})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := (scan.Scanner{Store: d, Prober: stubProber{}}).Scan(ctx, lib); err != nil {
			t.Fatal(err)
		}
		return lib
	}
	byName := func(lib catalog.Library) map[string]catalog.Title {
		ts, err := d.LibraryTitles(ctx, lib.ID)
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]catalog.Title{}
		for _, x := range ts {
			out[x.Name] = x
		}
		return out
	}

	videos := scanned("Videos", "musicvideo", files("Band - Rude (Explicit).mp4", "Band - Mixed.mp4", "Band - Mixed (Explicit).mp4", "Band - Plain.mp4"))
	music := scanned("Music", "music", files("Band/Loud/01 Swear (Explicit).mp3", "Band/Loud/02 Nice (Clean).mp3",
		"Band/Calm/01 Lullaby (Clean).mp3", "Band/Calm/02 Hush [Clean].mp3"))
	books := scanned("Books", "book", files("Stephen King/It.epub", "Eric Carle/The Very Busy Spider.epub", "Someone/Unknown.epub"))

	v, m, b := byName(videos), byName(music), byName(books)
	if len(v) != 3 || len(m) != 2 || len(b) != 3 {
		t.Fatalf("titles: %d videos %d albums %d books (%v %v %v)", len(v), len(m), len(b), v, m, b)
	}
	// A comic's ComicInfo age, a book's source age and the cache's age.
	if _, err := d.Pool.Exec(ctx, `UPDATE versions SET file_age = 17 FROM editions e
		WHERE e.id = versions.edition_id AND e.title_id = $1`, b["It"].ID); err != nil {
		t.Fatal(err)
	}
	carle := b["The Very Busy Spider"]
	zero := 0
	if err := d.SaveLookup(ctx, carle.ID, match.Found{OLWorkID: "OL1W", Name: carle.Name, MinAge: &zero, MinAgeSource: "openlibrary"}); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Pool.Exec(ctx, `UPDATE titles SET cache_extra = '{"min_age": 16}' WHERE id = $1`, v["Plain"].ID); err != nil {
		t.Fatal(err)
	}
	thirteen := 13
	if _, err := d.SetUnratedMinAge(ctx, books.ID, &thirteen); err != nil {
		t.Fatal(err)
	}

	want := map[int64][2]string{ // rating, from
		v["Rude"].ID:    {"Explicit", catalog.RatingFromFiles},
		v["Mixed"].ID:   {"", ""}, // one explicit file, one not: nothing for the whole title
		v["Plain"].ID:   {"16+", catalog.RatingFromCache},
		m["Loud"].ID:    {"", ""},
		m["Calm"].ID:    {"All ages", catalog.RatingFromFiles},
		b["It"].ID:      {"17+", catalog.RatingFromFiles},
		carle.ID:        {"All ages", "openlibrary"},
		b["Unknown"].ID: {"13+", catalog.RatingFromLibrary},
	}
	check := func(when string) {
		t.Helper()
		for id, w := range want {
			x, err := d.Title(ctx, id)
			if err != nil {
				t.Fatal(err)
			}
			got, from := catalog.EffectiveRating(x, "US")
			_, sqlRating, err := d.TitleGate(ctx, id, "US", true)
			if err != nil {
				t.Fatal(err)
			}
			if got != w[0] || from != w[1] || sqlRating != got {
				t.Errorf("%s: %s = %q from %q (SQL %q), want %q from %q", when, x.Name, got, from, sqlRating, w[0], w[1])
			}
		}
	}
	check("sources")

	// The explicit song is marked, the clean one too; a limited viewer
	// loses only the explicit file.
	eds, err := d.AlbumTracks(ctx, m["Loud"].ID)
	if err != nil {
		t.Fatal(err)
	}
	marks := map[string]string{}
	for _, e := range eds {
		for _, tr := range e.Tracks {
			for _, x := range tr.Versions {
				marks[tr.Name] = map[bool]string{true: "explicit", false: "clean"}[*x.Explicit]
			}
		}
	}
	if len(marks) != 2 || !strings.HasPrefix(marks[firstKey(marks, "Swear")], "explicit") || marks[firstKey(marks, "Nice")] != "clean" {
		t.Errorf("track marks %v", marks)
	}

	// A PG-13 viewer (US): explicit is 18 by default, so hidden; 13+, 16+
	// and 17+ follow their ages; unrated titles stay hidden.
	visible := func(lib catalog.Library) string {
		t.Helper()
		inUse, err := d.RatingsInUse(ctx, "US", true)
		if err != nil {
			t.Fatal(err)
		}
		viewer := catalog.Viewer{AgeLimit: "PG-13", Region: "US"}
		f := catalog.TitleFilter{Limited: true, Region: "US", Allowed: viewer.AllowedRatings(inUse), Subscribed: true}
		ts, _, err := d.BrowseTitles(ctx, lib.ID, catalog.BrowseQuery{Sort: catalog.SortTitle, Limit: 50, Region: "US", Subscribed: true, Access: f})
		if err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, x := range ts {
			names = append(names, x.Name)
		}
		return strings.Join(names, ", ")
	}
	if got := visible(videos); got != "" {
		t.Errorf("PG-13 sees videos %q", got)
	}
	if got := visible(books); got != "Unknown, The Very Busy Spider" { // sorted without "The"
		t.Errorf("PG-13 sees books %q", got)
	}
	catalog.SetExplicitAge(13)
	if got := visible(videos); got != "Rude" {
		t.Errorf("with explicit as 13+, PG-13 sees videos %q", got)
	}
	catalog.SetExplicitAge(catalog.DefaultExplicitAge)

	// "Not rated" filter, then a hand rating for everything by an artist
	// beats every other source.
	ts, _, err := d.BrowseTitles(ctx, music.ID, catalog.BrowseQuery{Sort: catalog.SortTitle, Limit: 50, Region: "US", Ratings: []string{catalog.RatingNone}})
	if err != nil || len(ts) != 1 || ts[0].Name != "Loud" {
		t.Errorf("not rated: %v %v", ts, err)
	}
	n, err := d.RateTitles(ctx, books.ID, catalog.BrowseQuery{Artist: "stephen king", Region: "US"}, "US", "18+")
	if err != nil || n != 1 {
		t.Fatalf("rate King: %d %v", n, err)
	}
	want[b["It"].ID] = [2]string{"18+", catalog.RatingFromHand}
	check("after a hand rating")
}

// firstKey is the key of m that starts with prefix.
func firstKey(m map[string]string, prefix string) string {
	for k := range m {
		if strings.HasPrefix(k, prefix) {
			return k
		}
	}
	return ""
}
