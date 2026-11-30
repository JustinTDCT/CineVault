package db

import (
	"context"
	"testing"

	"github.com/JustinTDCT/CineVault/internal/catalog"
	"github.com/JustinTDCT/CineVault/internal/scan"
	"github.com/JustinTDCT/CineVault/internal/tmdb"
)

// TestIntegrationCollections: a TMDb collection made from the server's
// movies with placeholders for the rest, any copy owning an entry, custom
// orders with sections, each person's choice, collections by hand, and a
// deleted TMDb collection not made again.
func TestIntegrationCollections(t *testing.T) {
	d := testDatabase(t)
	ctx := context.Background()
	if _, err := d.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	movie := func(lib int64, name string, year, tmdbID int, coll bool) int64 {
		t.Helper()
		id, err := d.FindOrCreateTitle(ctx, lib, "movie", scan.ParsedName{Title: name, SortName: name, Year: year})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := d.FindOrCreateEdition(ctx, id, "theatrical", 0); err != nil {
			t.Fatal(err)
		}
		m := tmdb.Movie{ID: tmdbID, Title: name, ReleaseDate: "1979-05-25"}
		if coll {
			m.Collection = &struct {
				ID   int    `json:"id"`
				Name string `json:"name"`
			}{ID: 8091, Name: "Alien Collection"}
		}
		if err := d.SaveMatch(ctx, id, m); err != nil {
			t.Fatal(err)
		}
		return id
	}
	var libs []int64
	for _, n := range []string{"Movies", "Kids"} {
		l, err := d.CreateLibrary(ctx, catalog.Library{Name: n, MediaType: "movie", Paths: []string{t.TempDir()}})
		if err != nil {
			t.Fatal(err)
		}
		libs = append(libs, l.ID)
	}
	alien := movie(libs[0], "Alien", 1979, 348, true)
	alienKids := movie(libs[1], "Alien", 1979, 348, true)
	heat := movie(libs[0], "Heat", 1995, 949, false)

	due, err := d.AutoCollectionsDue(ctx)
	if err != nil || len(due) != 1 || due[0].TMDbID != 8091 || !due[0].Fetched.IsZero() {
		t.Fatalf("due %+v %v", due, err)
	}
	parts := []catalog.CollectionPart{{TMDbID: 348, Name: "Alien", ReleaseDate: "1979-05-25"},
		{TMDbID: 679, Name: "Aliens", ReleaseDate: "1986-07-18", PosterURL: "https://image.tmdb.org/t/p/w500/x.jpg"}}
	if err := d.SaveAutoCollection(ctx, due[0], "Ripley and the xenomorphs.", "", "", parts); err != nil {
		t.Fatal(err)
	}
	// Again without TMDb: nothing doubles.
	if err := d.SaveAutoCollection(ctx, due[0], "", "", "", nil); err != nil {
		t.Fatal(err)
	}
	cs, err := d.Collections(ctx, 0)
	if err != nil || len(cs) != 1 {
		t.Fatalf("collections %+v %v", cs, err)
	}
	c := cs[0]
	if c.Name != "Alien Collection" || c.TMDbCollectionID != 8091 || c.Description == "" || len(c.Entries) != 2 {
		t.Fatalf("collection %+v", c)
	}
	byName := map[string]catalog.CollectionEntry{}
	for _, e := range c.Entries {
		byName[e.Name] = e
	}
	if got := byName["Alien"].Titles; len(got) != 2 || got[0] != alien || got[1] != alienKids {
		t.Errorf("Alien is owned by both copies: %v", got)
	}
	if aliens := byName["Aliens"]; len(aliens.Titles) != 0 || aliens.PosterURL == "" || aliens.Year != 1986 {
		t.Errorf("Aliens is a placeholder: %+v", aliens)
	}
	if due, _ := d.AutoCollectionsDue(ctx); len(due) != 1 || due[0].Fetched.IsZero() {
		t.Errorf("read time kept: %+v", due)
	}

	// Taken out by hand: making from TMDb doesn't put it back; adding it by
	// hand does.
	if err := d.RemoveFromCollection(ctx, c.ID, byName["Aliens"].ID); err != nil {
		t.Fatal(err)
	}
	if err := d.RemoveFromCollection(ctx, c.ID, byName["Alien"].ID); err != nil {
		t.Fatal(err)
	}
	if err := d.SaveAutoCollection(ctx, due[0], "", "", "", parts); err != nil {
		t.Fatal(err)
	}
	if c, _ = d.Collection(ctx, c.ID); len(c.Entries) != 0 {
		t.Fatalf("taken out, back again: %+v", c.Entries)
	}
	if err := d.AddToCollection(ctx, c.ID, []int64{alien}); err != nil {
		t.Fatal(err)
	}
	if err := d.SaveAutoCollection(ctx, due[0], "", "", "", parts); err != nil {
		t.Fatal(err)
	}
	if c, _ = d.Collection(ctx, c.ID); len(c.Entries) != 1 || c.Entries[0].Name != "Alien" {
		t.Fatalf("Alien added again by hand: %+v", c.Entries)
	}
	// Aliens back as a placeholder for the rest of the test.
	if _, err := d.Pool.Exec(ctx, `DELETE FROM collection_removed`); err != nil {
		t.Fatal(err)
	}
	if err := d.SaveAutoCollection(ctx, due[0], "", "", "", parts); err != nil {
		t.Fatal(err)
	}
	c, _ = d.Collection(ctx, c.ID)
	byName = map[string]catalog.CollectionEntry{}
	for _, e := range c.Entries {
		byName[e.Name] = e
	}

	// A custom order with a section, chosen, then deleted.
	items := []catalog.OrderItem{{Section: "Ripley"}, {EntryID: byName["Aliens"].ID}, {EntryID: byName["Alien"].ID}}
	oid, err := d.SaveCollectionOrder(ctx, c.ID, 0, "Story order", items)
	if err != nil {
		t.Fatal(err)
	}
	order := catalog.CustomOrder(oid)
	if err := d.EditCollection(ctx, c.ID, catalog.CollectionEdit{DefaultOrder: &order}); err != nil {
		t.Fatal(err)
	}
	if err := d.ChooseOrder(ctx, c.ID, order); err != nil {
		t.Fatal(err)
	}
	if err := d.ChooseOrder(ctx, c.ID, order); err != nil { // again: replaces
		t.Fatal(err)
	}
	c, _ = d.Collection(ctx, c.ID)
	if len(c.Orders) != 1 || len(c.Orders[0].Items) != 3 || c.Orders[0].Items[0].Section != "Ripley" || c.DefaultOrder != order {
		t.Fatalf("order %+v default %q", c.Orders, c.DefaultOrder)
	}
	if chosen, _ := d.ChosenOrders(ctx); chosen[c.ID] != order {
		t.Errorf("chosen %v", chosen)
	}
	if _, err := d.SaveCollectionOrder(ctx, c.ID, oid, "Story", items[1:]); err != nil {
		t.Fatal(err)
	}
	if c, _ = d.Collection(ctx, c.ID); c.Orders[0].Name != "Story" || len(c.Orders[0].Items) != 2 {
		t.Errorf("renamed order %+v", c.Orders)
	}
	if err := d.DeleteCollectionOrder(ctx, c.ID, oid); err != nil {
		t.Fatal(err)
	}
	if c, _ = d.Collection(ctx, c.ID); len(c.Orders) != 0 || c.DefaultOrder != catalog.OrderRelease {
		t.Errorf("after deleting the order: %+v %q", c.Orders, c.DefaultOrder)
	}
	if chosen, _ := d.ChosenOrders(ctx); chosen[c.ID] != "" {
		t.Errorf("choice of a deleted order stays: %v", chosen)
	}

	// By hand: Heat and Alien, keyed by TMDb ID; adding again changes nothing.
	mine, err := d.CreateCollection(ctx, "Favourites", "", []int64{heat, alien})
	if err != nil {
		t.Fatal(err)
	}
	if err := d.AddToCollection(ctx, mine, []int64{alienKids}); err != nil {
		t.Fatal(err)
	}
	fav, _ := d.Collection(ctx, mine)
	if len(fav.Entries) != 2 || fav.TMDbCollectionID != 0 {
		t.Fatalf("favourites %+v", fav.Entries)
	}
	if err := d.RemoveFromCollection(ctx, mine, fav.Entries[0].ID); err != nil {
		t.Fatal(err)
	}
	if err := d.RemoveFromCollection(ctx, c.ID, fav.Entries[1].ID); err != catalog.ErrNotFound {
		t.Errorf("another collection's entry: %v", err)
	}

	// Deleting the TMDb collection keeps it from being made again.
	if err := d.DeleteCollection(ctx, c.ID); err != nil {
		t.Fatal(err)
	}
	if due, _ := d.AutoCollectionsDue(ctx); len(due) != 0 {
		t.Errorf("a deleted TMDb collection is due again: %+v", due)
	}
	if _, err := d.Collection(ctx, c.ID); err != catalog.ErrNotFound {
		t.Errorf("deleted: %v", err)
	}
}
