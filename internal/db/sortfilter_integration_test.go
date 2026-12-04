package db

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/JustinTDCT/CineVault/internal/catalog"
	"github.com/JustinTDCT/CineVault/internal/scan"
	"github.com/JustinTDCT/CineVault/internal/tmdb"
)

// Libraries sort by date added, release date, year, rating and runtime,
// and filter by genre, age rating (in the region; a subscriber's from the
// cache) and years; the facets list what's there.
func TestIntegrationSortAndFilter(t *testing.T) {
	d := testDatabase(t)
	ctx := context.Background()
	if _, err := d.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	lib, err := d.CreateLibrary(ctx, catalog.Library{Name: "Movies", MediaType: "movie", Paths: []string{t.TempDir()}})
	if err != nil {
		t.Fatal(err)
	}
	type movie struct {
		name, released string
		year           int
		rating         float64
		runtime        int
		genres         []string
		us, gb         string
	}
	ids := map[string]int64{}
	for i, m := range []movie{
		{"Alien", "1979-05-25", 1979, 8.2, 117, []string{"Horror", "Science Fiction"}, "R", "18"},
		{"Aliens", "1986-07-18", 1986, 7.9, 137, []string{"Action", "Science Fiction"}, "R", "15"},
		{"Toy Story", "1995-11-22", 1995, 8.0, 81, []string{"Animation", "Family"}, "G", "U"},
		{"Unrated Thing", "", 2001, 0, 0, []string{"Horror"}, "", ""},
	} {
		id, err := d.FindOrCreateTitle(ctx, lib.ID, "movie", scan.ParsedName{Title: m.name, SortName: scan.SortName(m.name), Year: m.year})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := d.FindOrCreateEdition(ctx, id, "theatrical", 0); err != nil {
			t.Fatal(err)
		}
		mv := tmdb.Movie{ID: 100 + i, Title: m.name, ReleaseDate: m.released, VoteAverage: m.rating, Runtime: m.runtime}
		for _, g := range m.genres {
			mv.Genres = append(mv.Genres, struct {
				Name string `json:"name"`
			}{g})
		}
		if m.us != "" {
			mv.TVRatings = []tmdb.AgeRating{{Country: "US", Rating: m.us}, {Country: "GB", Rating: m.gb}}
		}
		if err := d.SaveMatch(ctx, id, mv); err != nil {
			t.Fatal(err)
		}
		// Added in this order, a day apart.
		if _, err := d.Pool.Exec(ctx, `UPDATE titles SET created_at = now() - make_interval(days => 10 - $2) WHERE id = $1`, id, i); err != nil {
			t.Fatal(err)
		}
		ids[m.name] = id
	}
	names := func(q catalog.BrowseQuery) string {
		t.Helper()
		if q.Limit == 0 {
			q.Limit = 60
		}
		if q.Region == "" {
			q.Region = "US"
		}
		ts, _, err := d.BrowseTitles(ctx, lib.ID, q)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, x := range ts {
			out = append(out, x.Name)
		}
		return strings.Join(out, ", ")
	}
	for _, c := range []struct {
		q    catalog.BrowseQuery
		want string
	}{
		{catalog.BrowseQuery{Sort: catalog.SortTitle}, "Alien, Aliens, Toy Story, Unrated Thing"},
		{catalog.BrowseQuery{Sort: catalog.SortTitle, Desc: true}, "Unrated Thing, Toy Story, Aliens, Alien"},
		{catalog.BrowseQuery{Sort: catalog.SortAdded, Desc: true}, "Unrated Thing, Toy Story, Aliens, Alien"},
		{catalog.BrowseQuery{Sort: catalog.SortReleased}, "Alien, Aliens, Toy Story, Unrated Thing"},
		{catalog.BrowseQuery{Sort: catalog.SortRating, Desc: true}, "Alien, Toy Story, Aliens, Unrated Thing"}, // no rating last
		{catalog.BrowseQuery{Sort: catalog.SortRuntime}, "Toy Story, Alien, Aliens, Unrated Thing"},
		{catalog.BrowseQuery{Sort: catalog.SortTitle, Genres: []string{"Horror"}}, "Alien, Unrated Thing"},
		{catalog.BrowseQuery{Sort: catalog.SortTitle, Genres: []string{"Family", "Action"}}, "Aliens, Toy Story"},
		{catalog.BrowseQuery{Sort: catalog.SortTitle, Ratings: []string{"R"}}, "Alien, Aliens"},
		{catalog.BrowseQuery{Sort: catalog.SortTitle, Ratings: []string{"15"}, Region: "GB"}, "Aliens"},
		{catalog.BrowseQuery{Sort: catalog.SortYear, YearFrom: 1980, YearTo: 1999}, "Aliens, Toy Story"},
	} {
		if got := names(c.q); got != c.want {
			t.Errorf("%+v:\n got %s\nwant %s", c.q, got, c.want)
		}
	}

	// A subscriber's age ratings come from the cache's record.
	if _, err := d.Pool.Exec(ctx, `UPDATE titles SET cache_extra = '{"content_ratings": [{"country": "US", "rating": "PG-13"}]}' WHERE id = $1`,
		ids["Aliens"]); err != nil {
		t.Fatal(err)
	}
	if got := names(catalog.BrowseQuery{Sort: catalog.SortTitle, Ratings: []string{"PG-13"}, Subscribed: true}); got != "Aliens" {
		t.Errorf("subscriber's PG-13 = %q", got)
	}
	if got := names(catalog.BrowseQuery{Sort: catalog.SortTitle, Ratings: []string{"PG-13"}}); got != "" {
		t.Errorf("free server sees the cache's rating: %q", got)
	}

	f, err := d.LibraryFacets(ctx, lib.ID, catalog.BrowseQuery{Region: "US"})
	if err != nil {
		t.Fatal(err)
	}
	if len(f.Genres) != 5 || f.Genres[0] != (catalog.FacetCount{Value: "Horror", Count: 2}) ||
		len(f.Ratings) != 3 || f.Ratings[0] != (catalog.FacetCount{Value: "R", Count: 2}) ||
		f.Ratings[2] != (catalog.FacetCount{Value: catalog.RatingNone, Count: 1}) || f.YearMin != 1979 || f.YearMax != 2001 {
		t.Errorf("facets = %+v", f)
	}
	letters, err := d.LibraryLetters(ctx, lib.ID, catalog.BrowseQuery{Genres: []string{"Horror"}, Region: "US"})
	if err != nil || len(letters) != 2 || letters[0].Count != 1 {
		t.Errorf("filtered letters = %+v, %v", letters, err)
	}

	// The title carries its ratings; a title matched before they were
	// stored is listed for the catch-up, and an empty list stops that.
	ti, err := d.Title(ctx, ids["Toy Story"])
	if err != nil || len(ti.ContentRatings) != 2 || ti.ContentRatings[1].Rating != "G" {
		t.Errorf("title ratings = %+v, %v", ti.ContentRatings, err)
	}
	if _, err := d.Pool.Exec(ctx, `UPDATE titles SET content_ratings = NULL WHERE id = $1`, ids["Alien"]); err != nil {
		t.Fatal(err)
	}
	need, err := d.TitlesNeedingRatings(ctx, lib.ID)
	if err != nil || len(need) != 1 || need[0].ID != ids["Alien"] {
		t.Fatalf("needing ratings = %+v, %v", need, err)
	}
	if err := d.SaveAgeRatings(ctx, ids["Alien"], nil); err != nil {
		t.Fatal(err)
	}
	if need, _ := d.TitlesNeedingRatings(ctx, lib.ID); len(need) != 0 {
		t.Errorf("still needing ratings: %+v", need)
	}

	// Accounts phase 2: a viewer limited to PG-13 in the US. Alien's ratings
	// were emptied above, so it's unrated now, like Unrated Thing.
	inUse, err := d.RatingsInUse(ctx, "US", false)
	if err != nil {
		t.Fatal(err)
	}
	kid := catalog.Viewer{AgeLimit: "PG-13", Region: "US"}
	limited := catalog.TitleFilter{Limited: true, Region: "US", Allowed: kid.AllowedRatings(inUse)}
	if got := names(catalog.BrowseQuery{Sort: catalog.SortTitle, Access: limited}); got != "Toy Story" {
		t.Errorf("PG-13 viewer sees %q", got)
	}
	limited.AllowUnrated = true
	if got := names(catalog.BrowseQuery{Sort: catalog.SortTitle, Access: limited}); got != "Alien, Toy Story, Unrated Thing" {
		t.Errorf("PG-13 viewer allowed unrated sees %q", got)
	}
	if f, err := d.LibraryFacets(ctx, lib.ID, catalog.BrowseQuery{Region: "US", Access: limited}); err != nil || len(f.Ratings) != 2 || f.Ratings[0].Value != "G" || f.Ratings[1].Value != catalog.RatingNone {
		t.Errorf("limited facets %+v %v", f, err)
	}
	if got := names(catalog.BrowseQuery{Sort: catalog.SortTitle, Access: catalog.TitleFilter{Hidden: []int64{lib.ID}}}); got != "" {
		t.Errorf("hidden library shows %q", got)
	}
	// A rating set by hand wins over the cache's, and lets a title through.
	pg := "PG"
	if err := d.EditTitle(ctx, ids["Aliens"], catalog.TitleEdit{ContentRating: &pg, ContentRatingRegion: "us"}); err != nil {
		t.Fatal(err)
	}
	limited.AllowUnrated = false
	inUse, _ = d.RatingsInUse(ctx, "US", true)
	limited.Allowed, limited.Subscribed = kid.AllowedRatings(inUse), true
	if got := names(catalog.BrowseQuery{Sort: catalog.SortTitle, Access: limited, Region: "US", Subscribed: true}); got != "Aliens, Toy Story" {
		t.Errorf("after rating Aliens PG by hand: %q", got)
	}
	lib2, rating, err := d.TitleGate(ctx, ids["Aliens"], "US", true)
	if err != nil || lib2 != lib.ID || rating != "PG" {
		t.Errorf("gate %d %q %v", lib2, rating, err)
	}
	if ti, _ := d.Title(ctx, ids["Aliens"]); !slices.Contains(ti.LockedFields, catalog.FieldContentRating) || len(ti.ContentRatings) != 2 {
		t.Errorf("hand rating: locks %v ratings %+v", ti.LockedFields, ti.ContentRatings)
	}

	// Access settings round-trip; levels for unknown libraries are dropped.
	u, err := d.CreateUser(ctx, catalog.NewUser{Kind: catalog.UserMember, Name: "Kid", Email: "kid@example.com", PasswordHash: "x"})
	if err != nil {
		t.Fatal(err)
	}
	if err := d.SetUserAccess(ctx, u.ID, catalog.UserAccess{Levels: map[int64]string{lib.ID: catalog.AccessEdit, 9999: catalog.AccessNone},
		AgeLimit: "PG-13", Region: "gb", AllowUnrated: true}); err != nil {
		t.Fatal(err)
	}
	a, err := d.UserAccess(ctx, u.ID)
	if err != nil || a.Levels[lib.ID] != catalog.AccessEdit || len(a.Levels) != 1 || a.AgeLimit != "PG-13" || a.Region != "GB" || !a.AllowUnrated {
		t.Errorf("access %+v %v", a, err)
	}
	// View is kept too: an adult library with no row is hidden, so View
	// must be written down to stick (seen on .60, 4 Dec).
	if err := d.SetUserAccess(ctx, u.ID, catalog.UserAccess{Levels: map[int64]string{lib.ID: catalog.AccessView}}); err != nil {
		t.Fatal(err)
	}
	if a, err := d.UserAccess(ctx, u.ID); err != nil || a.Levels[lib.ID] != catalog.AccessView {
		t.Errorf("view not kept: %+v %v", a, err)
	}
}
