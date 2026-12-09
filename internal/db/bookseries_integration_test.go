package db

import (
	"context"
	"testing"

	"github.com/JustinTDCT/CineVault/internal/catalog"
	"github.com/JustinTDCT/CineVault/internal/scan"
)

// Book series and authors (migration 0057): series grouped ignoring case,
// books in order, an author's books series first, and "More by authors
// you read".
func TestIntegrationBookSeries(t *testing.T) {
	d := testDatabase(t)
	ctx := context.Background()
	if _, err := d.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	lib, err := d.CreateLibrary(ctx, catalog.Library{Name: "Audiobooks", MediaType: "audiobook", Paths: []string{t.TempDir()}})
	if err != nil || !lib.BookSeries {
		t.Fatalf("%+v %v", lib, err)
	}
	book := func(name, author, series string, idx float64, year int) int64 {
		t.Helper()
		id, err := d.FindOrCreateTitle(ctx, lib.ID, "audiobook", scan.ParsedName{Title: name, SortName: name, Year: year})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := d.Pool.Exec(ctx, `UPDATE titles SET artist = $2, series = NULLIF($3, ''), series_index = NULLIF($4::numeric, 0), year = $5 WHERE id = $1`,
			id, author, series, idx, year); err != nil {
			t.Fatal(err)
		}
		ed, _ := d.FindOrCreateEdition(ctx, id, "unabridged", 3600)
		if err := d.UpsertVersion(ctx, ed, scan.NewVersion{Path: "/a/" + name + ".m4b", SizeBytes: 1, Fingerprint: name}); err != nil {
			t.Fatal(err)
		}
		return id
	}
	b1 := book("Leviathan Wakes", "James S. A. Corey", "The Expanse", 1, 2011)
	b2 := book("Caliban's War", "James S. A. Corey", "the expanse", 2, 2012)
	b4 := book("Cibola Burn", "James S. A. Corey", "The Expanse", 4, 2014)
	solo := book("Tiamat's Wrath short", "James S. A. Corey", "", 0, 2019)
	other := book("Dune", "Frank Herbert", "Dune", 1, 1965)
	book("Dune Messiah", "Frank Herbert", "Dune", 2, 1969)

	list, err := d.BookSeriesList(ctx, lib.ID, catalog.TitleFilter{})
	if err != nil || len(list) != 2 || list[0].Name != "Dune" || list[1].Name != "The Expanse" || list[1].Count != 3 ||
		list[1].Highest != 4 || list[1].First == nil || list[1].First.ID != b1 || list[1].Author != "James S. A. Corey" {
		t.Fatalf("series %+v %v", list, err)
	}
	books, err := d.SeriesBooks(ctx, lib.ID, "THE EXPANSE", catalog.TitleFilter{})
	if err != nil || len(books) != 3 || books[0].ID != b1 || books[1].ID != b2 || books[2].ID != b4 {
		t.Fatalf("books %v", err)
	}
	if m := catalog.SeriesMissing(books); len(m) != 1 || m[0] != 3 {
		t.Errorf("missing %v", m)
	}
	auth, err := d.AuthorBooks(ctx, lib.ID, "james s. a. corey", catalog.TitleFilter{})
	if err != nil || len(auth) != 4 || auth[0].ID != b1 || auth[3].ID != solo {
		t.Errorf("author %v", err)
	}
	// Nothing read yet: no author row. Finish book 1: the rest of Corey's.
	if r, _ := d.RecAuthorBooks(ctx, lib.ID, 10, catalog.TitleFilter{}); len(r) != 0 {
		t.Errorf("nothing read %d", len(r))
	}
	if _, err := d.Pool.Exec(ctx, `INSERT INTO watched (user_id, title_id) VALUES (NULL, $1)`, b1); err != nil {
		t.Fatal(err)
	}
	r, err := d.RecAuthorBooks(ctx, lib.ID, 10, catalog.TitleFilter{})
	if err != nil || len(r) != 3 || r[0].ID != b2 {
		t.Errorf("more by authors %d %v", len(r), err)
	}
	for _, x := range r {
		if x.ID == other || x.ID == b1 {
			t.Errorf("not by an author read, or already read: %d", x.ID)
		}
	}
	l2, err := d.SetLibraryBookSeries(ctx, lib.ID, false)
	if err != nil || l2.BookSeries {
		t.Errorf("switch %+v %v", l2, err)
	}
	if l3, _ := d.Library(ctx, lib.ID); l3.BookSeries {
		t.Error("Library() reads the switch")
	}
	d.SetLibraryBookSeries(ctx, lib.ID, true)
	if l3, _ := d.Library(ctx, lib.ID); !l3.BookSeries {
		t.Error("Library() reads the switch on")
	}
}
