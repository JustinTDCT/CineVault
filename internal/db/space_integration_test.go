package db

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/JustinTDCT/CineVault/internal/catalog"
	"github.com/JustinTDCT/CineVault/internal/scan"
)

// TestIntegrationSpaceUsed: each library's titles, files and bytes as of
// its last scan, missing files left out, and a file two libraries reach by
// different paths (a hard link here) counted once in the total.
func TestIntegrationSpaceUsed(t *testing.T) {
	d := testDatabase(t)
	ctx := context.Background()
	if _, err := d.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	movies, kids := filepath.Join(root, "movies"), filepath.Join(root, "kids")
	for _, dir := range []string{movies, kids} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	put := func(path string, n int) {
		if err := os.WriteFile(path, []byte(strings.Repeat("x", n)), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	alien := filepath.Join(movies, "Alien (1979).mkv")
	put(alien, 1000)
	put(filepath.Join(movies, "Heat (1995).mkv"), 500)
	gone := filepath.Join(movies, "Up (2009).mkv")
	put(gone, 250)
	if err := os.Link(alien, filepath.Join(kids, "Alien (1979).mkv")); err != nil {
		t.Skip("no hard links here:", err)
	}

	scanner := scan.Scanner{Store: d, Prober: stubProber{}}
	var libs []catalog.Library
	for _, l := range []catalog.Library{{Name: "Movies", Paths: []string{movies}}, {Name: "Kids", Paths: []string{kids}}} {
		l.MediaType = "movie"
		lib, err := d.CreateLibrary(ctx, l)
		if err != nil {
			t.Fatal(err)
		}
		libs = append(libs, lib)
	}
	before, err := d.SpaceUsed(ctx)
	if err != nil || len(before.Libraries) != 2 || before.Libraries[0].ScannedAt != nil || before.Bytes != 0 {
		t.Fatalf("before scanning: %+v %v", before, err)
	}
	for _, lib := range libs {
		if _, err := scanner.Scan(ctx, lib); err != nil {
			t.Fatal(err)
		}
	}
	// Up goes missing: it no longer counts.
	if err := os.Remove(gone); err != nil {
		t.Fatal(err)
	}
	if _, err := scanner.Scan(ctx, libs[0]); err != nil {
		t.Fatal(err)
	}

	u, err := d.SpaceUsed(ctx)
	if err != nil {
		t.Fatal(err)
	}
	m, k := u.Libraries[0], u.Libraries[1]
	if m.LibraryID != libs[0].ID || m.Titles != 2 || m.Files != 2 || m.Bytes != 1500 || m.SharedBytes != 1000 || m.ScannedAt == nil {
		t.Errorf("movies %+v", m)
	}
	if k.Titles != 1 || k.Files != 1 || k.Bytes != 1000 || k.SharedBytes != 1000 {
		t.Errorf("kids %+v", k)
	}
	if u.Files != 2 || u.Bytes != 1500 {
		t.Errorf("total %d files, %d bytes; want the hard-linked Alien once: 2, 1500", u.Files, u.Bytes)
	}
	if l, err := d.Library(ctx, libs[1].ID); err != nil || l.ScannedAt == nil {
		t.Errorf("scanned_at %+v %v", l.ScannedAt, err)
	}
}
