package db

import (
	"context"
	"testing"

	"github.com/JustinTDCT/CineVault/internal/catalog"
	"github.com/JustinTDCT/CineVault/internal/match"
	"github.com/JustinTDCT/CineVault/internal/scan"
)

// Books matched on Google Books or Audible are credited and stay off the
// cache; a file bringing an ASIN or ISBN gets a title that wasn't found
// looked up again.
func TestIntegrationBookSources(t *testing.T) {
	d := testDatabase(t)
	ctx := context.Background()
	if _, err := d.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	lib, err := d.CreateLibrary(ctx, catalog.Library{Name: "Audiobooks", MediaType: "audiobook", Paths: []string{t.TempDir()}})
	if err != nil {
		t.Fatal(err)
	}
	newBook := func(title string) int64 {
		t.Helper()
		id, err := d.FindOrCreateTitle(ctx, lib.ID, "audiobook", scan.ParsedName{Title: title, SortName: title, Artist: "Franklin Horton"})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := d.FindOrCreateEdition(ctx, id, "unabridged", 0); err != nil {
			t.Fatal(err)
		}
		return id
	}
	willie, blood := newBook("Willie"), newBook("Blood And Banjos")

	// Not found, then a file brings an ASIN: looked up again, with it.
	if err := d.SaveMatchFailure(ctx, blood, "not_found", "no match"); err != nil {
		t.Fatal(err)
	}
	if err := d.SetFileIDs(ctx, blood, scan.FileIDs{ASIN: "B08G9PRS1K"}); err != nil {
		t.Fatal(err)
	}
	items, err := d.LookupItems(ctx, lib.ID, false)
	if err != nil || len(items) != 2 {
		t.Fatalf("items %+v %v", items, err)
	}
	for _, it := range items {
		if it.ID == blood && it.ASIN != "B08G9PRS1K" {
			t.Errorf("asin not passed on: %+v", it)
		}
	}
	// The same ASIN again changes nothing.
	if err := d.SaveMatchFailure(ctx, blood, "not_found", "no match"); err != nil {
		t.Fatal(err)
	}
	if err := d.SetFileIDs(ctx, blood, scan.FileIDs{ASIN: "B08G9PRS1K"}); err != nil {
		t.Fatal(err)
	}
	if items, _ := d.LookupItems(ctx, lib.ID, false); len(items) != 1 {
		t.Errorf("same ASIN retried: %+v", items)
	}

	// A Google Books match.
	if err := d.SaveLookup(ctx, willie, match.Found{GoogleBooksID: "gb1", Source: "Google Books", Name: "Willie",
		Overview: "A story.", Series: "Defeated Creek", SeriesIndex: 1}); err != nil {
		t.Fatal(err)
	}
	got, err := d.Title(ctx, willie)
	if err != nil {
		t.Fatal(err)
	}
	if got.MatchSource != "Google Books" || got.GoogleBooksID != "gb1" || got.OLWorkID != "" || got.MatchStatus != "matched" {
		t.Errorf("google match: %+v", got)
	}
	if _, ok, err := d.TitleCacheKey(ctx, willie); ok || err != nil {
		t.Errorf("a Google Books match has a cache key: %v %v", ok, err)
	}

	// An Audible match keeps the files' ASIN and fills the narrator.
	if err := d.SaveLookup(ctx, blood, match.Found{ASIN: "B08G9PRS1K", Source: "Audible", Name: "Blood and Banjos", Narrator: "Kevin Pierce"}); err != nil {
		t.Fatal(err)
	}
	got, _ = d.Title(ctx, blood)
	if got.MatchSource != "Audible" || got.ASIN != "B08G9PRS1K" || got.Name != "Blood and Banjos" {
		t.Errorf("audible match: %+v", got)
	}
	if _, ok, _ := d.TitleCacheKey(ctx, blood); ok {
		t.Error("an Audible match has a cache key")
	}
	ft, err := d.FixTitle(ctx, blood)
	if err != nil || ft.MatchID != "B08G9PRS1K" {
		t.Errorf("fix title %+v %v", ft, err)
	}

	// Moving to Open Library brings a cache key and forgets Google's ID.
	if err := d.SaveLookup(ctx, willie, match.Found{OLWorkID: "OL1W", Source: "Open Library", Name: "Willie"}); err != nil {
		t.Fatal(err)
	}
	got, _ = d.Title(ctx, willie)
	if got.GoogleBooksID != "" || got.OLWorkID != "OL1W" || got.MatchSource != "Open Library" {
		t.Errorf("open library: %+v", got)
	}
	if _, ok, _ := d.TitleCacheKey(ctx, willie); !ok {
		t.Error("no cache key for an Open Library match")
	}
}
