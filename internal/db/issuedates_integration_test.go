package db

import (
	"context"
	"testing"
	"time"

	"github.com/JustinTDCT/CineVault/internal/catalog"
	"github.com/JustinTDCT/CineVault/internal/match"
	"github.com/JustinTDCT/CineVault/internal/scan"
)

// Comic issues' release dates (migration 0056): the file's date wins over
// Comic Vine's; a series is asked about once per volume, and again when an
// issue is added.
func TestIntegrationIssueDates(t *testing.T) {
	d := testDatabase(t)
	ctx := context.Background()
	if _, err := d.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	lib, err := d.CreateLibrary(ctx, catalog.Library{Name: "Comics", MediaType: "comic", Paths: []string{t.TempDir()}})
	if err != nil {
		t.Fatal(err)
	}
	series, _ := d.FindOrCreateTitle(ctx, lib.ID, "comic", scan.ParsedName{Title: "Saga", SortName: "saga"})
	ed, _ := d.FindOrCreateEdition(ctx, series, "original", 0)
	issue := func(n int) int64 {
		t.Helper()
		id, err := d.FindOrCreateTrack(ctx, series, 1, n*100, "Issue", "")
		if err != nil {
			t.Fatal(err)
		}
		p := "/c/Saga " + itoa(n) + ".cbz"
		if err := d.UpsertVersion(ctx, ed, scan.NewVersion{Path: p, SizeBytes: 1, Fingerprint: p, TrackID: id, PageCount: 20}); err != nil {
			t.Fatal(err)
		}
		return id
	}
	one, two := issue(1), issue(2)
	// Issue 1's file says 16 May 2012.
	if err := d.SetIssueDate(ctx, one, time.Date(2012, 5, 16, 0, 0, 0, 0, time.UTC), "day"); err != nil {
		t.Fatal(err)
	}
	// Not matched yet: nothing to ask Comic Vine.
	if s, _ := d.ComicSeriesToDate(ctx, 10); len(s) != 0 {
		t.Fatalf("unmatched %+v", s)
	}
	d.Pool.Exec(ctx, `UPDATE titles SET comicvine_id = 49901 WHERE id = $1`, series)
	s, err := d.ComicSeriesToDate(ctx, 10)
	if err != nil || len(s) != 1 || s[0].VolumeID != 49901 {
		t.Fatalf("to date %+v %v", s, err)
	}
	if err := d.SaveIssueDates(ctx, s[0], []match.DatedIssue{
		{Track: 100, Date: time.Date(2012, 3, 14, 0, 0, 0, 0, time.UTC), Precision: "day"},
		{Track: 200, Date: time.Date(2012, 4, 1, 0, 0, 0, 0, time.UTC), Precision: "month"},
	}); err != nil {
		t.Fatal(err)
	}
	eds, err := d.AlbumTracks(ctx, series)
	if err != nil || len(eds) != 1 || len(eds[0].Tracks) != 2 {
		t.Fatalf("tracks %+v %v", eds, err)
	}
	tr := eds[0].Tracks
	if tr[0].ReleaseDate != "2012-05-16" || tr[0].ReleaseFrom != "file" || tr[1].ReleaseDate != "2012-04-01" || tr[1].ReleasePrecision != "month" || tr[1].ReleaseFrom != "comicvine" {
		t.Errorf("dates %+v %+v", tr[0], tr[1])
	}
	if s, _ := d.ComicSeriesToDate(ctx, 10); len(s) != 0 {
		t.Errorf("asked again with nothing new: %+v", s)
	}
	// A new issue's file: asked again.
	time.Sleep(10 * time.Millisecond)
	issue(3)
	if s, _ := d.ComicSeriesToDate(ctx, 10); len(s) != 1 {
		t.Errorf("new issue not asked about: %+v", s)
	}
	// A file that stops giving a date falls back to nothing (Comic Vine's on the next run).
	if err := d.SetIssueDate(ctx, one, time.Time{}, ""); err != nil {
		t.Fatal(err)
	}
	if err := d.SetIssueDate(ctx, two, time.Time{}, ""); err != nil {
		t.Fatal(err)
	}
	eds, _ = d.AlbumTracks(ctx, series)
	if eds[0].Tracks[0].ReleaseDate != "" || eds[0].Tracks[1].ReleaseFrom != "comicvine" {
		t.Errorf("after the files changed %+v %+v", eds[0].Tracks[0], eds[0].Tracks[1])
	}
}
