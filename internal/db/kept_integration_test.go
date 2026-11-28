package db

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/JustinTDCT/CineVault/internal/catalog"
	"github.com/JustinTDCT/CineVault/internal/scan"
	"github.com/JustinTDCT/CineVault/internal/tmdb"
)

// Deleting a library keeps what was asked for, and a library rebuilt over
// the same files (in a new folder) gets it back by the files' fingerprints.
func TestIntegrationDeleteLibraryKeeps(t *testing.T) {
	d := testDatabase(t)
	ctx := context.Background()
	if _, err := d.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	put := func(dir, name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	oldDir := t.TempDir()
	put(oldDir, "Alien (1979).mkv", "alien file")
	put(oldDir, "Heat (1995).mkv", "heat file")
	lib, err := d.CreateLibrary(ctx, catalog.Library{Name: "Movies", MediaType: "movie", Paths: []string{oldDir}})
	if err != nil {
		t.Fatal(err)
	}
	scanner := scan.Scanner{Store: d, Prober: stubProber{}}
	if _, err := scanner.Scan(ctx, lib); err != nil {
		t.Fatal(err)
	}
	byName := func(libID int64) map[string]catalog.Title {
		t.Helper()
		titles, err := d.LibraryTitles(ctx, libID)
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]catalog.Title{}
		for _, x := range titles {
			out[x.Name] = x
		}
		return out
	}
	old := byName(lib.ID)
	alien := old["Alien"]
	if alien.ID == 0 {
		t.Fatalf("titles = %v", old)
	}
	// A fixed match, an edit, an upload and progress.
	if err := d.SaveMatch(ctx, alien.ID, tmdb.Movie{ID: 348, Title: "Alien", Tagline: "In space no one can hear you scream.", PosterPath: "/alien.jpg"}); err != nil {
		t.Fatal(err)
	}
	sort := "Alien 1"
	if err := d.EditTitle(ctx, alien.ID, catalog.TitleEdit{SortName: &sort}); err != nil {
		t.Fatal(err)
	}
	if _, err := d.SaveTitleArt(ctx, alien.ID, "poster", "image/png", []byte("png bytes")); err != nil {
		t.Fatal(err)
	}
	v := alien.Editions[0].Versions[0]
	if _, err := d.SaveProgress(ctx, alien.ID, catalog.Progress{VersionID: v.ID, PositionSeconds: 1234.5}); err != nil {
		t.Fatal(err)
	}
	if _, err := d.SetPosterOverlays(ctx, lib.ID, []byte(`{"spots":{}}`)); err != nil {
		t.Fatal(err)
	}

	gone, err := d.DeleteLibrary(ctx, lib.ID, catalog.Keep{Details: true, Art: true, Progress: true, Overlays: true})
	if err != nil {
		t.Fatal(err)
	}
	// Heat was never matched, edited or played: nothing to keep for it.
	if gone.Titles != 2 || gone.Kept != 1 || !gone.KeptOverlays {
		t.Errorf("deleted = %+v", gone)
	}
	if _, err := d.Library(ctx, lib.ID); !errors.Is(err, catalog.ErrNotFound) {
		t.Errorf("library still there: %v", err)
	}
	if k, err := d.Kept(ctx); err != nil || k.Titles != 1 || len(k.Overlays) != 1 || k.Overlays[0].LibraryName != "Movies" {
		t.Errorf("kept = %+v %v", k, err)
	}
	if _, err := d.DeleteLibrary(ctx, lib.ID, catalog.Keep{}); !errors.Is(err, catalog.ErrNotFound) {
		t.Errorf("second delete: %v", err)
	}

	// The same files on a new share, in a new library of the same kind.
	newDir := t.TempDir()
	put(newDir, "Alien.1979.1080p.mkv", "alien file")
	put(newDir, "Heat (1995).mkv", "heat file")
	lib2, err := d.CreateLibrary(ctx, catalog.Library{Name: "Movies", MediaType: "movie", Paths: []string{newDir}})
	if err != nil {
		t.Fatal(err)
	}
	if string(lib2.PosterOverlays) != `{"spots": {}}` && string(lib2.PosterOverlays) != `{"spots":{}}` {
		t.Errorf("overlays = %s", lib2.PosterOverlays)
	}
	if _, err := scanner.Scan(ctx, lib2); err != nil {
		t.Fatal(err)
	}
	now := byName(lib2.ID)
	a := now["Alien"]
	if a.ID == 0 || a.ID == alien.ID {
		t.Fatalf("titles = %v", now)
	}
	got, err := d.Title(ctx, a.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.SortName != "Alien 1" || got.TMDbID != 348 || got.Tagline != "In space no one can hear you scream." || got.MatchStatus != "matched" {
		t.Errorf("details not back: %+v", got)
	}
	if !got.PosterCustom || !strings.HasPrefix(got.PosterURL, "/api/art/") {
		t.Fatalf("poster = %q custom=%v", got.PosterURL, got.PosterCustom)
	}
	var artID int64
	for _, c := range strings.TrimPrefix(got.PosterURL, "/api/art/") {
		artID = artID*10 + int64(c-'0')
	}
	if ct, data, err := d.TitleArt(ctx, artID); err != nil || ct != "image/png" || string(data) != "png bytes" {
		t.Errorf("art = %q %q %v", ct, data, err)
	}
	if p, ok, err := d.Progress(ctx, a.ID); err != nil || !ok || p.PositionSeconds != 1234.5 {
		t.Errorf("progress = %+v %v %v", p, ok, err)
	}
	if h := now["Heat"]; h.MatchStatus != "unmatched" {
		t.Errorf("heat = %+v", h)
	}
	// All given back: nothing waits any more.
	if k, err := d.Kept(ctx); err != nil || k.Titles != 0 || len(k.Overlays) != 0 {
		t.Errorf("kept after = %+v %v", k, err)
	}

	// Keeping nothing keeps nothing.
	if gone, err := d.DeleteLibrary(ctx, lib2.ID, catalog.Keep{}); err != nil || gone.Titles != 2 || gone.Kept != 0 {
		t.Errorf("delete clean = %+v %v", gone, err)
	}
	if k, err := d.Kept(ctx); err != nil || k.Titles != 0 || len(k.Overlays) != 0 {
		t.Errorf("kept clean = %+v %v", k, err)
	}
	lib3, err := d.CreateLibrary(ctx, catalog.Library{Name: "Movies", MediaType: "movie", Paths: []string{newDir}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := scanner.Scan(ctx, lib3); err != nil {
		t.Fatal(err)
	}
	if x := byName(lib3.ID)["Alien"]; x.SortName == "Alien 1" {
		t.Errorf("clean rebuild kept the edit: %+v", x)
	}

	// Forget drops what's waiting.
	if _, err := d.DeleteLibrary(ctx, lib3.ID, catalog.Keep{Progress: true, Overlays: true}); err != nil {
		t.Fatal(err)
	}
	if err := d.ForgetKept(ctx); err != nil {
		t.Fatal(err)
	}
	if k, err := d.Kept(ctx); err != nil || k.Titles != 0 || len(k.Overlays) != 0 {
		t.Errorf("kept after forget = %+v %v", k, err)
	}
}
