package db

import (
	"context"
	"errors"
	"testing"

	"github.com/JustinTDCT/CineVault/internal/catalog"
	"github.com/JustinTDCT/CineVault/internal/phash"
	"github.com/JustinTDCT/CineVault/internal/scan"
)

// Gather pHash's queue: automatic per library, Deep scan, files that
// change, files that fail, and Run now.
func TestIntegrationPHashQueue(t *testing.T) {
	d := testDatabase(t)
	ctx := context.Background()
	if _, err := d.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	films, err := d.CreateLibrary(ctx, catalog.Library{Name: "Films", MediaType: "movie", Paths: []string{t.TempDir()}})
	if err != nil {
		t.Fatal(err)
	}
	shows, err := d.CreateLibrary(ctx, catalog.Library{Name: "Shows", MediaType: "tv", Paths: []string{t.TempDir()}})
	if err != nil {
		t.Fatal(err)
	}
	music, err := d.CreateLibrary(ctx, catalog.Library{Name: "Music", MediaType: "music", Paths: []string{t.TempDir()}})
	if err != nil {
		t.Fatal(err)
	}
	add := func(lib catalog.Library, name, path string) int64 {
		t.Helper()
		id, err := d.FindOrCreateTitle(ctx, lib.ID, lib.MediaType, scan.ParsedName{Title: name, SortName: name})
		if err != nil {
			t.Fatal(err)
		}
		typ := "theatrical"
		if lib.MediaType == "music" {
			typ = "original"
		}
		if lib.MediaType == "tv" {
			typ = "broadcast"
		}
		ed, err := d.FindOrCreateEdition(ctx, id, typ, 100)
		if err != nil {
			t.Fatalf("%s: %v", typ, err)
		}
		nv := scan.NewVersion{Path: path, SizeBytes: 1000, Fingerprint: path}
		nv.Info.DurationSeconds = 100
		if err := d.UpsertVersion(ctx, ed, nv); err != nil {
			t.Fatal(err)
		}
		var v int64
		if err := d.Pool.QueryRow(ctx, `SELECT id FROM versions WHERE path = $1`, path).Scan(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	a := add(films, "Alien", "/f/Alien.mkv")
	b := add(films, "Aliens", "/f/Aliens.mkv")
	ep := add(shows, "Show", "/s/Show.mkv")
	add(music, "Album", "/m/song.flac")

	due := func(p phash.Plan) map[int64]phash.Job {
		t.Helper()
		jobs, err := d.PHashDue(ctx, p, 10)
		if err != nil {
			t.Fatal(err)
		}
		out := map[int64]phash.Job{}
		for _, j := range jobs {
			out[j.VersionID] = j
		}
		return out
	}

	// Nothing gathers automatically: nothing is due.
	if got := due(phash.Plan{}); len(got) != 0 {
		t.Fatalf("due with nothing on: %v", got)
	}
	// Films gather: their two files are due (quick only), not the show's
	// or the song.
	films1 := phash.Plan{Quick: []int64{films.ID}}
	got := due(films1)
	if len(got) != 2 || !got[a].NeedQuick || got[a].NeedDeep || got[a].Duration != 100 || got[a].SizeBytes != 1000 {
		t.Fatalf("films due %+v", got)
	}
	if err := d.SavePHash(ctx, phash.Result{VersionID: a, SizeBytes: 1000, Duration: 100, Quick: []uint64{1, 2, 0}}); err != nil {
		t.Fatal(err)
	}
	if err := d.SavePHash(ctx, phash.Result{VersionID: b, SizeBytes: 1000, Duration: 100, Err: errors.New("no frame could be read")}); err != nil {
		t.Fatal(err)
	}
	if got := due(films1); len(got) != 0 {
		t.Fatalf("due after hashing (a failure rests 30 days): %+v", got)
	}

	// Deep scan for films: only the deep part of the hashed file is due.
	filmsDeep := phash.Plan{Quick: []int64{films.ID}, Deep: []int64{films.ID}}
	if got := due(filmsDeep); len(got) != 1 || got[a].NeedQuick || !got[a].NeedDeep {
		t.Fatalf("deep due %+v", got)
	}
	if err := d.SavePHash(ctx, phash.Result{VersionID: a, SizeBytes: 1000, Duration: 100, Deep: make([]uint64, 100), DeepStep: 1}); err != nil {
		t.Fatal(err)
	}
	var quick, deep []byte
	if err := d.Pool.QueryRow(ctx, `SELECT quick, deep FROM version_phash WHERE version_id = $1`, a).Scan(&quick, &deep); err != nil ||
		len(phash.Unpack(quick)) != 3 || len(phash.Unpack(deep)) != 100 {
		t.Fatalf("a deep scan keeps the quick hashes: %d %d %v", len(quick), len(deep), err)
	}
	c, err := d.PHashCounts(ctx, filmsDeep)
	if err != nil || c != (PHashCounts{Files: 3, Hashed: 1, Deep: 1, Failed: 1, Waiting: 0}) {
		t.Fatalf("counts %+v, %v", c, err)
	}

	// A file that changes is hashed again from scratch.
	if _, err := d.Pool.Exec(ctx, `UPDATE versions SET size_bytes = 2000 WHERE id = $1`, a); err != nil {
		t.Fatal(err)
	}
	if got := due(filmsDeep); !got[a].NeedQuick || !got[a].NeedDeep {
		t.Fatalf("a changed file %+v", got)
	}
	if err := d.SavePHash(ctx, phash.Result{VersionID: a, SizeBytes: 2000, Duration: 100, Quick: []uint64{5}}); err != nil {
		t.Fatal(err)
	}
	if err := d.Pool.QueryRow(ctx, `SELECT deep FROM version_phash WHERE version_id = $1`, a).Scan(&deep); err != nil || deep != nil {
		t.Fatalf("the old deep hashes stay: %d %v", len(deep), err)
	}

	// Run now: the show isn't gathered automatically, but queued it's due,
	// first; the failed film too. The song never is.
	n, err := d.QueuePHash(ctx, shows.ID, 0, true)
	if err != nil || n != 1 {
		t.Fatalf("queue shows: %d %v", n, err)
	}
	if n, err := d.QueuePHash(ctx, 0, 0, false); err != nil || n != 2 {
		t.Fatalf("queue everything: %d %v (the show again and the failed film)", n, err)
	}
	jobs, err := d.PHashDue(ctx, phash.Plan{}, 10)
	if err != nil || len(jobs) != 2 || jobs[0].VersionID != b || jobs[1].VersionID != ep || !jobs[1].NeedDeep || !jobs[1].NeedQuick {
		t.Fatalf("queued %+v %v", jobs, err)
	}
	if err := d.SavePHash(ctx, phash.Result{VersionID: ep, SizeBytes: 1000, Duration: 100, Quick: []uint64{7}, Deep: []uint64{7, 8}, DeepStep: 1}); err != nil {
		t.Fatal(err)
	}
	var queued, wantDeep bool
	if err := d.Pool.QueryRow(ctx, `SELECT queued, want_deep FROM version_phash WHERE version_id = $1`, ep).Scan(&queued, &wantDeep); err != nil || queued || wantDeep {
		t.Fatalf("done: queued %v want_deep %v %v", queued, wantDeep, err)
	}
	if n, err := d.QueuePHash(ctx, shows.ID, 0, true); err != nil || n != 0 {
		t.Fatalf("nothing left to do for the show: %d %v", n, err)
	}
}
