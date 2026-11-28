package db

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/JustinTDCT/CineVault/internal/catalog"
	"github.com/JustinTDCT/CineVault/internal/scan"
	"github.com/JustinTDCT/CineVault/internal/tmdb"
)

// The Edit dialog: chosen and uploaded art wins over lookups and is locked;
// a sort title set by hand survives renames and lookups; original title,
// tagline and directors are editable.
func TestIntegrationEditDialog(t *testing.T) {
	d := testDatabase(t)
	ctx := context.Background()
	if _, err := d.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	lib, err := d.CreateLibrary(ctx, catalog.Library{Name: "Movies", MediaType: "movie", Paths: []string{t.TempDir()}})
	if err != nil {
		t.Fatal(err)
	}
	id, err := d.FindOrCreateTitle(ctx, lib.ID, "movie", scan.ParsedName{Title: "Star Wars The Rise Of Skywalker", SortName: "star wars the rise of skywalker"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.FindOrCreateEdition(ctx, id, "theatrical", 0); err != nil {
		t.Fatal(err)
	}
	match := func() {
		t.Helper()
		if err := d.SaveMatch(ctx, id, tmdb.Movie{ID: 181812, Title: "Star Wars: The Rise of Skywalker", Tagline: "The saga will end.",
			OriginalTitle: "Star Wars: Episode IX", PosterPath: "/tmdb.jpg", BackdropPath: "/back.jpg",
			Credits: tmdb.Credits{Crew: []tmdb.CrewMember{{Name: "J.J. Abrams", Job: "Director"}}}}); err != nil {
			t.Fatal(err)
		}
	}
	match()
	get := func() catalog.Title {
		t.Helper()
		x, err := d.Title(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		return x
	}

	// Sort title by hand: kept through a rename and a new lookup.
	sort := "SW11 Star Wars"
	if err := d.EditTitle(ctx, id, catalog.TitleEdit{SortName: &sort}); err != nil {
		t.Fatal(err)
	}
	name := "Star Wars: Episode IX"
	if err := d.EditTitle(ctx, id, catalog.TitleEdit{Name: &name}); err != nil {
		t.Fatal(err)
	}
	match()
	x := get()
	if x.SortName != "SW11 Star Wars" || x.Name != "Star Wars: Episode IX" || !slices.Contains(x.LockedFields, "sort_name") {
		t.Errorf("sort title: %q %q %v", x.SortName, x.Name, x.LockedFields)
	}
	// An empty sort title sorts by the name again.
	empty := ""
	if err := d.EditTitle(ctx, id, catalog.TitleEdit{SortName: &empty}); err != nil {
		t.Fatal(err)
	}
	if x := get(); x.SortName != "star wars: episode ix" || slices.Contains(x.LockedFields, "sort_name") {
		t.Errorf("sort title cleared: %q %v", x.SortName, x.LockedFields)
	}

	orig, tag, dirs := "Episode IX", "Every generation has a legend.", []string{"J.J. Abrams", " Colin Trevorrow ", "J.J. Abrams", ""}
	if err := d.EditTitle(ctx, id, catalog.TitleEdit{OriginalTitle: &orig, Tagline: &tag, Directors: &dirs}); err != nil {
		t.Fatal(err)
	}
	match()
	x = get()
	if x.OriginalTitle != orig || x.Tagline != tag || !slices.Equal(x.Directors, []string{"J.J. Abrams", "Colin Trevorrow"}) {
		t.Errorf("edited fields after a lookup: %q %q %v", x.OriginalTitle, x.Tagline, x.Directors)
	}

	// Art: a chosen URL, then an upload, then back to the automatic art.
	if x.PosterURL != tmdb.ImageBaseURL+"w500/tmdb.jpg" || x.PosterCustom {
		t.Errorf("automatic poster: %q", x.PosterURL)
	}
	if err := d.SetTitleArt(ctx, id, "poster", "https://image.tmdb.org/t/p/w780/other.jpg"); err != nil {
		t.Fatal(err)
	}
	match()
	if x := get(); x.PosterURL != "https://image.tmdb.org/t/p/w780/other.jpg" || !x.PosterCustom || !slices.Contains(x.LockedFields, "poster") {
		t.Errorf("chosen poster: %q %v", x.PosterURL, x.LockedFields)
	}
	u, err := d.SaveTitleArt(ctx, id, "background", "image/png", []byte("\x89PNG..."))
	if err != nil {
		t.Fatal(err)
	}
	if x := get(); x.BackdropURL != u || !x.BackdropCustom {
		t.Errorf("uploaded background: %q, want %q", x.BackdropURL, u)
	}
	var artID int64
	if err := d.Pool.QueryRow(ctx, `SELECT id FROM title_art WHERE title_id = $1`, id).Scan(&artID); err != nil {
		t.Fatal(err)
	}
	if ct, data, err := d.TitleArt(ctx, artID); err != nil || ct != "image/png" || string(data) != "\x89PNG..." {
		t.Errorf("stored image: %q %q %v", ct, data, err)
	}
	// A second upload replaces the first.
	u2, _ := d.SaveTitleArt(ctx, id, "background", "image/png", []byte("\x89PNG2"))
	if _, _, err := d.TitleArt(ctx, artID); !errors.Is(err, catalog.ErrNotFound) || u2 == u {
		t.Errorf("old upload kept: %v", err)
	}
	if err := d.ClearTitleArt(ctx, id, "background"); err != nil {
		t.Fatal(err)
	}
	x = get()
	var left int
	_ = d.Pool.QueryRow(ctx, `SELECT count(*) FROM title_art WHERE title_id = $1`, id).Scan(&left)
	if x.BackdropURL != tmdb.ImageBaseURL+"w1280/back.jpg" || x.BackdropCustom || slices.Contains(x.LockedFields, "backdrop") || left != 0 {
		t.Errorf("background reset: %q %v left %d", x.BackdropURL, x.LockedFields, left)
	}
	if err := d.SetTitleArt(ctx, id+100, "poster", "https://a/b.jpg"); !errors.Is(err, catalog.ErrNotFound) {
		t.Errorf("no title: %v", err)
	}
	if _, err := d.SaveTitleArt(ctx, id+100, "poster", "image/png", []byte("x")); !errors.Is(err, catalog.ErrNotFound) {
		t.Errorf("upload for no title: %v", err)
	}
	if err := d.SetTitleArt(ctx, id, "logo", "https://a/b.jpg"); !errors.Is(err, ErrBadArtKind) {
		t.Errorf("logo: %v", err)
	}
}
