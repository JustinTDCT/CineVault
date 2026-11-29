package db

import (
	"context"
	"strings"
	"testing"

	"github.com/JustinTDCT/CineVault/internal/catalog"
	"github.com/JustinTDCT/CineVault/internal/scan"
)

// Browsing pages through a library from a letter on, # first, and a
// library grouped by artist sorts and letters by artist.
func TestIntegrationBrowse(t *testing.T) {
	d := testDatabase(t)
	ctx := context.Background()
	if _, err := d.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	add := func(lib catalog.Library, title, artist string) {
		t.Helper()
		id, err := d.FindOrCreateTitle(ctx, lib.ID, lib.MediaType, scan.ParsedName{Title: title, SortName: scan.SortName(title), Artist: artist})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := d.FindOrCreateEdition(ctx, id, "theatrical", 0); err != nil {
			t.Fatal(err)
		}
	}
	names := func(ts []catalog.Title) (out []string) {
		for _, x := range ts {
			out = append(out, x.Name)
		}
		return out
	}

	movies, err := d.CreateLibrary(ctx, catalog.Library{Name: "Movies", MediaType: "movie", Paths: []string{t.TempDir()}})
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"Zodiac", "The Abyss", "2 Fast 2 Furious", "Aliens", "Blade Runner", "#Followers", "Éclair", "Brazil"} {
		add(movies, n, "")
	}
	// A title with no edition yet isn't listed or counted.
	if _, err := d.FindOrCreateTitle(ctx, movies.ID, "movie", scan.ParsedName{Title: "Half Made", SortName: "half made"}); err != nil {
		t.Fatal(err)
	}

	letters, err := d.LibraryLetters(ctx, movies.ID, catalog.BrowseQuery{ByArtist: false})
	if err != nil {
		t.Fatal(err)
	}
	want := []catalog.LetterCount{{Letter: "#", Count: 3}, {Letter: "A", Count: 2}, {Letter: "B", Count: 2}, {Letter: "Z", Count: 1}}
	if len(letters) != len(want) {
		t.Fatalf("letters: %+v", letters)
	}
	for i := range want {
		if letters[i] != want[i] {
			t.Errorf("letter %d: %+v, want %+v", i, letters[i], want[i])
		}
	}

	page, more, err := d.BrowseTitles(ctx, movies.ID, catalog.BrowseQuery{ByArtist: false, Offset: 0, Limit: 4, Sort: catalog.SortTitle})
	if err != nil || !more || len(page) != 4 {
		t.Fatalf("first page: %v %v %v", names(page), more, err)
	}
	if page[3].Name != "The Abyss" || len(page[0].Editions) != 1 {
		t.Errorf("first page: %v", names(page))
	}
	rest, more, _ := d.BrowseTitles(ctx, movies.ID, catalog.BrowseQuery{ByArtist: false, Offset: 4, Limit: 4, Sort: catalog.SortTitle})
	if more || len(rest) != 4 || rest[0].Name != "Aliens" || rest[3].Name != "Zodiac" {
		t.Errorf("second page: %v %v", names(rest), more)
	}
	fromB, more, _ := d.BrowseTitles(ctx, movies.ID, catalog.BrowseQuery{ByArtist: false, From: "B", Offset: 0, Limit: 60, Sort: catalog.SortTitle})
	if more || len(fromB) != 3 || fromB[0].Name != "Blade Runner" || fromB[1].Name != "Brazil" || fromB[2].Name != "Zodiac" {
		t.Errorf("from B: %v", names(fromB))
	}
	if none, more, err := d.BrowseTitles(ctx, movies.ID, catalog.BrowseQuery{ByArtist: false, From: "C", Offset: 3, Limit: 60, Sort: catalog.SortTitle}); err != nil || more || len(none) != 0 {
		t.Errorf("past the end: %v %v %v", names(none), more, err)
	}

	books, err := d.CreateLibrary(ctx, catalog.Library{Name: "eBooks", MediaType: "book", Paths: []string{t.TempDir()}})
	if err != nil {
		t.Fatal(err)
	}
	add(books, "The Two Towers", "J.R.R. Tolkien")
	add(books, "Beowulf", "J.R.R. Tolkien & Christopher Tolkien")
	add(books, "Alas, Babylon", "Pat Frank")
	add(books, "The Hobbit", "J.R.R. Tolkien")
	add(books, "Unfinished Tales", "J.R.R. Tolkien & Christopher Tolkien")
	page, _, _ = d.BrowseTitles(ctx, books.ID, catalog.BrowseQuery{ByArtist: true, Offset: 0, Limit: 60, Sort: catalog.SortTitle})
	got := names(page)
	wantBooks := []string{"The Hobbit", "The Two Towers", "Beowulf", "Unfinished Tales", "Alas, Babylon"}
	for i := range wantBooks {
		if i >= len(got) || got[i] != wantBooks[i] {
			t.Fatalf("books by author: %v, want %v", got, wantBooks)
		}
	}
	if fromP, _, _ := d.BrowseTitles(ctx, books.ID, catalog.BrowseQuery{ByArtist: true, From: "P", Offset: 0, Limit: 60, Sort: catalog.SortTitle}); len(fromP) != 1 || fromP[0].Name != "Alas, Babylon" {
		t.Errorf("books from P: %v", names(fromP))
	}
	if bl, _ := d.LibraryLetters(ctx, books.ID, catalog.BrowseQuery{ByArtist: true}); len(bl) != 2 || bl[0] != (catalog.LetterCount{Letter: "J", Count: 4}) {
		t.Errorf("book letters: %+v", bl)
	}
}

// A library's poster overlay layout: saved, read back, and reset.
func TestIntegrationPosterOverlays(t *testing.T) {
	d := testDatabase(t)
	ctx := context.Background()
	if _, err := d.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	lib, err := d.CreateLibrary(ctx, catalog.Library{Name: "Movies", MediaType: "movie", Paths: []string{t.TempDir()}})
	if err != nil {
		t.Fatal(err)
	}
	if lib, _ := d.Library(ctx, lib.ID); lib.PosterOverlays != nil {
		t.Errorf("new library: %s", lib.PosterOverlays)
	}
	saved, err := d.SetPosterOverlays(ctx, lib.ID, []byte(`{"right":[{"type":"ratings","options":{"tmdb":true}}]}`))
	if err != nil || !strings.Contains(string(saved.PosterOverlays), `"ratings"`) {
		t.Fatalf("save: %s %v", saved.PosterOverlays, err)
	}
	all, _ := d.Libraries(ctx)
	if len(all) != 1 || !strings.Contains(string(all[0].PosterOverlays), `"tmdb": true`) {
		t.Errorf("listed: %s", all[0].PosterOverlays)
	}
	if reset, err := d.SetPosterOverlays(ctx, lib.ID, nil); err != nil || reset.PosterOverlays != nil {
		t.Errorf("reset: %s %v", reset.PosterOverlays, err)
	}
	if _, err := d.SetPosterOverlays(ctx, lib.ID+9, nil); err == nil {
		t.Error("no library: accepted")
	}
}
