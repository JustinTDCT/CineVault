package db

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/JustinTDCT/CineVault/internal/catalog"
	"github.com/JustinTDCT/CineVault/internal/phash"
	"github.com/JustinTDCT/CineVault/internal/scan"
)

// A Pictures library: one title per file (two IMG_0001 in different
// folders stay apart), read from the files alone, listed by date, type,
// place, folder and name, and fingerprinted once each.
func TestIntegrationPictures(t *testing.T) {
	d := testDatabase(t)
	ctx := context.Background()
	if _, err := d.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	cp := func(from, to string, mt time.Time) {
		t.Helper()
		b, err := os.ReadFile(filepath.Join("..", "picture", "testdata", from))
		if err != nil {
			t.Fatal(err)
		}
		p := filepath.Join(root, to)
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, b, 0o644); err != nil {
			t.Fatal(err)
		}
		os.Chtimes(p, mt, mt)
	}
	cp("camera.jpg", "Trip/IMG_0001.jpg", time.Now())
	cp("plain.jpg", "Home/IMG_0001.jpg", time.Date(2022, 3, 4, 15, 30, 0, 0, time.Local))
	cp("dated.png", "Home/Scans/letter.png", time.Now())
	os.WriteFile(filepath.Join(root, "notes.txt"), []byte("not a picture"), 0o644)

	lib, err := d.CreateLibrary(ctx, catalog.Library{Name: "Pictures", MediaType: "picture", Paths: []string{root}})
	if err != nil {
		t.Fatal(err)
	}
	res, err := (scan.Scanner{Store: d, Prober: stubProber{}}).Scan(ctx, lib)
	if err != nil || len(res.Errors) != 0 {
		t.Fatalf("scan %+v %v", res, err)
	}
	list := func(sort string) []catalog.Picture {
		t.Helper()
		ps, total, err := d.Pictures(ctx, lib.ID, sort, false, 0, 50, catalog.TitleFilter{})
		if err != nil || total != 3 || len(ps) != 3 {
			t.Fatalf("%s: %d of %d, %v", sort, len(ps), total, err)
		}
		return ps
	}
	byTaken := list("taken")
	if byTaken[0].Folder != "Trip" || byTaken[0].Name != "IMG_0001" || byTaken[0].Group != "July 2024" || byTaken[0].Camera != "Canon EOS R5" {
		t.Errorf("newest %+v", byTaken[0])
	}
	if byTaken[0].Place == "" || byTaken[0].Latitude == nil || byTaken[0].Width != 32 || byTaken[0].Orientation != 6 {
		t.Errorf("place and size %+v", byTaken[0])
	}
	if p := byTaken[1]; p.Folder != "Home" || !p.TakenFromFile || p.Group != "March 2022" || p.Place != "" {
		t.Errorf("no date inside: %+v", p)
	}
	if p := byTaken[2]; p.Folder != "Home/Scans" || p.Name != "letter" || p.Format != "PNG" || p.TakenFromFile {
		t.Errorf("oldest %+v", p)
	}
	if g := list("type"); g[0].Group != "JPEG" || g[2].Group != "PNG" {
		t.Errorf("by type %v %v", g[0].Group, g[2].Group)
	}
	if g := list("place"); g[0].Group != byTaken[0].Place || g[2].Group != "No location in the file" {
		t.Errorf("by place %q %q", g[0].Group, g[2].Group)
	}
	if g := list("folder"); g[0].Group != "Home" || g[1].Group != "Home/Scans" || g[2].Group != "Trip" {
		t.Errorf("by folder %q %q %q", g[0].Group, g[1].Group, g[2].Group)
	}
	f, err := d.PictureFile(ctx, byTaken[0].VersionID)
	if err != nil || f.Format != "JPEG" || f.Orientation != 6 || filepath.Base(f.Path) != "IMG_0001.jpg" || f.LibraryID != lib.ID {
		t.Errorf("file %+v %v", f, err)
	}

	// Scanning again changes nothing.
	if _, err := (scan.Scanner{Store: d, Prober: stubProber{}}).Scan(ctx, lib); err != nil {
		t.Fatal(err)
	}
	list("taken")

	// Gather pHash: one hash each, never a deep scan.
	jobs, err := d.PHashDue(ctx, phash.Plan{Quick: []int64{lib.ID}, Deep: []int64{lib.ID}}, 10)
	if err != nil || len(jobs) != 3 || !jobs[0].Still || jobs[0].NeedDeep {
		t.Fatalf("phash jobs %+v %v", jobs, err)
	}
	// Pictures stay out of Recently added.
	if recent, err := d.RecentTitles(ctx, 10, catalog.TitleFilter{}); err != nil || len(recent) != 0 {
		t.Errorf("recently added %v %v", recent, err)
	}
}
