package db

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/JustinTDCT/CineVault/internal/catalog"
	"github.com/JustinTDCT/CineVault/internal/dupes"
	"github.com/JustinTDCT/CineVault/internal/phash"
	"github.com/JustinTDCT/CineVault/internal/scan"
)

// The Duplicates page: hashes loaded per library, a run's groups, a
// decision kept by the group's key, and a deleted file forgotten.
func TestIntegrationDuplicates(t *testing.T) {
	d := testDatabase(t)
	ctx := context.Background()
	if _, err := d.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for _, n := range []string{"Alien (1979).mkv", "Alien (1979) 4K.mkv", "Heat (1995).mkv"} {
		if err := os.WriteFile(filepath.Join(dir, n), []byte(n), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	lib, err := d.CreateLibrary(ctx, catalog.Library{Name: "Movies", MediaType: "movie", Paths: []string{dir}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := (scan.Scanner{Store: d, Prober: stubProber{}}).Scan(ctx, lib); err != nil {
		t.Fatal(err)
	}
	titles, _ := d.LibraryTitles(ctx, lib.ID)
	var ids []int64
	for _, tt := range titles {
		for _, e := range tt.Editions {
			for _, v := range e.Versions {
				ids = append(ids, v.ID)
			}
		}
	}
	if len(ids) != 3 {
		t.Fatalf("files: %v", ids)
	}
	// Hashes: the two Aliens alike, Heat different.
	alike := []uint64{0x9e3779b97f4a7c15, 0xbf58476d1ce4e5b9, 0x94d049bb133111eb, 0x2545f4914f6cdd1d, 0xd6e8feb86659fd93,
		0xa0761d6478bd642f, 0xe7037ed1a0b428db, 0x8ebc6af09c88c6e3, 0x589965cc75374cc3}
	other := make([]uint64, 9)
	for i, h := range alike {
		other[i] = ^h
	}
	for i, id := range ids {
		q := alike
		if i == 2 {
			q = other
		}
		var size int64
		if err := d.Pool.QueryRow(ctx, `SELECT size_bytes FROM versions WHERE id = $1`, id).Scan(&size); err != nil {
			t.Fatal(err)
		}
		if err := d.SavePHash(ctx, phash.Result{VersionID: id, SizeBytes: size, Duration: 7020.4, Quick: q}); err != nil {
			t.Fatal(err)
		}
	}
	files, unhashed, err := d.DupHashes(ctx, []int64{lib.ID})
	if err != nil || len(files) != 3 || unhashed != 0 {
		t.Fatalf("hashes %d %d %v", len(files), unhashed, err)
	}
	if fs, _, _ := d.DupHashes(ctx, []int64{lib.ID + 100}); len(fs) != 0 {
		t.Error("another library's files loaded")
	}
	run, err := d.StartDupRun(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := d.FinishDupRun(ctx, run, 3, 0, 0, dupes.Find(files), nil); err != nil {
		t.Fatal(err)
	}
	groups, err := d.DupGroups(ctx)
	if err != nil || len(groups) != 1 {
		t.Fatalf("groups %+v %v", groups, err)
	}
	g := groups[0]
	if g.Kind != "same" || len(g.Files) != 2 || g.Files[0].TitleName == "" || g.Files[0].LibraryName != "Movies" || !g.CanMerge || !g.CanDelete {
		t.Errorf("group %+v", g)
	}

	// Ignored: still listed, with its decision; Show again forgets it.
	if err := d.DecideDup(ctx, g, catalog.DupDecision{Action: "ignore"}); err != nil {
		t.Fatal(err)
	}
	groups, _ = d.DupGroups(ctx)
	if len(groups) != 1 || groups[0].Decision == nil || groups[0].Decision.Action != "ignore" {
		t.Fatalf("after ignore %+v", groups)
	}
	if err := d.ForgetDupDecision(ctx, g.Key); err != nil {
		t.Fatal(err)
	}
	if groups, _ = d.DupGroups(ctx); groups[0].Decision != nil {
		t.Error("still decided")
	}

	// A delete that failed stays listed until the file is gone.
	keep, drop := g.Files[0], g.Files[1]
	if err := d.DecideDup(ctx, g, catalog.DupDecision{Action: "delete", Keep: keep.VersionID, State: "delete_failed",
		Failures: []catalog.DupFailure{{VersionID: drop.VersionID, Path: drop.Path, Error: "read-only file system"}}}); err != nil {
		t.Fatal(err)
	}
	groups, _ = d.DupGroups(ctx)
	if dec := groups[0].Decision; dec == nil || dec.State != "delete_failed" || len(dec.Failures) != 1 || groups[0].Keep != keep.VersionID {
		t.Fatalf("delete failed: %+v", groups[0])
	}
	// Both in one title already (the scan put them together), with
	// someone's place on the copy.
	if drop.TitleID != keep.TitleID {
		t.Fatalf("expected one title: %+v %+v", keep, drop)
	}
	if _, err := d.SaveProgress(ctx, keep.TitleID, catalog.Progress{VersionID: drop.VersionID, PositionSeconds: 300}); err != nil {
		t.Fatal(err)
	}
	// Deleted by hand, and forgotten: the place moves to the kept file.
	if err := d.ForgetDeletedFile(ctx, drop.VersionID, keep.VersionID); err != nil {
		t.Fatal(err)
	}
	if p, ok, _ := d.Progress(ctx, keep.TitleID); !ok || p.VersionID != keep.VersionID || p.PositionSeconds != 300 {
		t.Errorf("progress %+v %v", p, ok)
	}
	groups, _ = d.DupGroups(ctx)
	if dec := groups[0].Decision; dec.State != "done" || len(dec.Failures) != 0 || !groups[0].Files[1].Gone {
		t.Errorf("after deleting by hand: %+v", groups[0])
	}
	if x, err := d.Title(ctx, keep.TitleID); err != nil || len(x.Editions) == 0 {
		t.Errorf("kept title %v", err)
	}
	if fs, _ := d.LibraryFolders(ctx, lib.ID); len(fs) != 1 || fs[0] != dir {
		t.Errorf("folders %v", fs)
	}
}
