package db

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/JustinTDCT/CineVault/internal/catalog"
	"github.com/JustinTDCT/CineVault/internal/scan"
)

// Subtitle downloads: which files the job looks at, per-library languages,
// wants and their retries, and downloads replacing each other.
func TestIntegrationSubtitleDownloads(t *testing.T) {
	d := testDatabase(t)
	ctx := context.Background()
	if _, err := d.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	films, _ := d.CreateLibrary(ctx, catalog.Library{Name: "Films", MediaType: "movie", Paths: []string{t.TempDir()}})
	anime, _ := d.CreateLibrary(ctx, catalog.Library{Name: "Anime", MediaType: "movie", Paths: []string{t.TempDir()}})
	home, _ := d.CreateLibrary(ctx, catalog.Library{Name: "Home", MediaType: "movie", Kind: catalog.KindPersonal, Paths: []string{t.TempDir()}})
	add := func(lib catalog.Library, name, path string, tmdb int) int64 {
		t.Helper()
		id, err := d.FindOrCreateTitle(ctx, lib.ID, lib.MediaType, scan.ParsedName{Title: name, SortName: name})
		if err != nil {
			t.Fatal(err)
		}
		if tmdb > 0 {
			if _, err := d.Pool.Exec(ctx, `UPDATE titles SET tmdb_id = $2, imdb_id = 'tt0090605' WHERE id = $1`, id, tmdb); err != nil {
				t.Fatal(err)
			}
		}
		ed, err := d.FindOrCreateEdition(ctx, id, "theatrical", 100)
		if err != nil {
			t.Fatal(err)
		}
		if err := d.UpsertVersion(ctx, ed, scan.NewVersion{Path: path, SizeBytes: 1000, Fingerprint: path}); err != nil {
			t.Fatal(err)
		}
		var v int64
		d.Pool.QueryRow(ctx, `SELECT id FROM versions WHERE path = $1`, path).Scan(&v)
		return v
	}
	aliens := add(films, "Aliens", "/f/Aliens.mkv", 679)
	add(films, "Unmatched", "/f/Unknown.mkv", 0)
	akira := add(anime, "Akira", "/a/Akira.mkv", 149)
	add(home, "Party", "/h/Party.mkv", 0)
	if _, err := d.SetLibrarySubtitleLanguages(ctx, anime.ID, []string{"eng", "jpn"}); err != nil {
		t.Fatal(err)
	}
	server := []string{"eng"}
	ts, err := d.SubtitleTargets(ctx, server, 10)
	if err != nil || len(ts) != 2 || ts[0].VersionID != akira || ts[1].VersionID != aliens {
		t.Fatalf("targets %+v %v", ts, err)
	}
	if !ts[1].Movie || ts[1].TMDbID != 679 || ts[1].IMDbID != "tt0090605" || len(ts[0].Languages) != 2 {
		t.Errorf("target %+v / %+v", ts[1], ts[0])
	}
	if _, err := d.SubtitleTarget(ctx, 99999, server); !errors.Is(err, catalog.ErrNotFound) {
		t.Errorf("missing target %v", err)
	}
	// Aliens has English; Akira has English but Japanese is missing.
	next := time.Now().Add(24 * time.Hour)
	for _, w := range []catalog.SubtitleWant{
		{VersionID: aliens, Language: "eng", State: catalog.SubtitlePresent, CheckedSize: 1000},
		{VersionID: akira, Language: "eng", State: catalog.SubtitlePresent, CheckedSize: 1000},
		{VersionID: akira, Language: "jpn", State: catalog.SubtitleMissing, Tries: 1, NextAt: &next, CheckedSize: 1000, LastError: "none found"},
	} {
		if err := d.SetSubtitleWant(ctx, w); err != nil {
			t.Fatal(err)
		}
	}
	if ts, err := d.SubtitleTargets(ctx, server, 10); err != nil || len(ts) != 0 {
		t.Errorf("nothing due: %+v %v", ts, err)
	}
	c, err := d.SubtitleCounts(ctx, server)
	if err != nil || c.Waiting != 1 || c.ToCheck != 0 {
		t.Errorf("counts %+v %v", c, err)
	}
	// The server wanting Spanish too makes Aliens due again.
	if ts, _ := d.SubtitleTargets(ctx, []string{"eng", "spa"}, 10); len(ts) != 1 || ts[0].VersionID != aliens {
		t.Errorf("spanish: %+v", ts)
	}
	// A replaced file is checked again.
	d.Pool.Exec(ctx, `UPDATE versions SET size_bytes = 2000 WHERE id = $1`, aliens)
	if ts, _ := d.SubtitleTargets(ctx, server, 10); len(ts) != 1 {
		t.Errorf("replaced file: %+v", ts)
	}
	// Downloads: a second in the same language replaces the first.
	s1, old, err := d.SaveSubtitleDownload(ctx, catalog.SubtitleDownload{VersionID: akira, Language: "jpn", CacheID: "os-1", Score: 70, Path: "/data/v/a1.srt"})
	if err != nil || old != "" {
		t.Fatal(err, old)
	}
	s2, old, err := d.SaveSubtitleDownload(ctx, catalog.SubtitleDownload{VersionID: akira, Language: "jpn", CacheID: "os-2", Score: 100, HashMatch: true, Path: "/data/v/a2.srt"})
	if err != nil || old != "/data/v/a1.srt" || s2.ID != s1.ID {
		t.Fatalf("replace %v %q %d %d", err, old, s1.ID, s2.ID)
	}
	ds, _ := d.SubtitleDownloads(ctx, akira)
	if len(ds) != 1 || ds[0].CacheID != "os-2" || !ds[0].HashMatch {
		t.Errorf("downloads %+v", ds)
	}
	got, err := d.DeleteSubtitleDownload(ctx, akira, s2.ID)
	if err != nil || got.Path != "/data/v/a2.srt" {
		t.Fatal(got, err)
	}
	if ws, _ := d.SubtitleWants(ctx, akira); len(ws) != 2 || ws[1].State != catalog.SubtitleGaveUp {
		t.Errorf("after removing %+v", ws)
	}
	if err := d.ForgetSubtitleWants(ctx, 0); err != nil {
		t.Fatal(err)
	}
	if ws, _ := d.SubtitleWants(ctx, akira); len(ws) != 1 {
		t.Errorf("after forgetting %+v", ws)
	}
	if lib, _ := d.Library(ctx, anime.ID); len(lib.SubtitleLanguages) != 2 {
		t.Errorf("library %+v", lib)
	}
}
