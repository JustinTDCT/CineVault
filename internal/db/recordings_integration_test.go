package db

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/JustinTDCT/CineVault/internal/acoustid"
	"github.com/JustinTDCT/CineVault/internal/analysis"
	"github.com/JustinTDCT/CineVault/internal/catalog"
	"github.com/JustinTDCT/CineVault/internal/match"
	"github.com/JustinTDCT/CineVault/internal/scan"
	"github.com/JustinTDCT/CineVault/pkg/cacheapi"
)

// Recordings (migration 0030): files waiting for a fingerprint, the
// recording saved, marks shared from the cache applying to files with no
// mark of their own, only a file's own mark being contributed, and a
// changed file fingerprinted again.
func TestIntegrationRecordings(t *testing.T) {
	d := testDatabase(t)
	ctx := context.Background()
	if _, err := d.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	file := filepath.Join(dir, "a-ha - Take On Me (Official Video).mp4")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	lib, err := d.CreateLibrary(ctx, catalog.Library{Name: "Music Videos", MediaType: "musicvideo", Paths: []string{dir}})
	if err != nil {
		t.Fatal(err)
	}
	scanner := scan.Scanner{Store: d, Prober: stubProber{}}
	if _, err := scanner.Scan(ctx, lib); err != nil {
		t.Fatal(err)
	}
	if res, err := (match.MusicVideoMatcher{Store: d, Source: stubMB{}}).MatchLibrary(ctx, lib.ID); err != nil || res.Matched != 1 {
		t.Fatalf("match %+v %v", res, err)
	}

	// Settings → Analysis: the library follows its kind's setting unless it
	// chooses for itself.
	on, off := map[string]bool{"musicvideo": true}, map[string]bool{"musicvideo": false}
	if due, _ := d.FingerprintDue(ctx, off, 10); len(due) != 0 {
		t.Errorf("due while off for the server: %+v", due)
	}
	if on, _ := d.AnalysisAnywhere(ctx, analysis.Fingerprint, off); on {
		t.Error("on somewhere while off for the server")
	}
	yes, no := true, false
	if l, err := d.SetLibraryAnalysis(ctx, lib.ID, map[string]*bool{analysis.Fingerprint: &yes, analysis.PHash: &no}); err != nil ||
		len(l.Analysis) != 2 || !l.Analysis[analysis.Fingerprint] {
		t.Fatalf("library analysis %v %v", l.Analysis, err)
	}
	if on, _ := d.AnalysisAnywhere(ctx, analysis.Fingerprint, off); !on {
		t.Error("the library turned it on")
	}
	due, err := d.FingerprintDue(ctx, off, 10)
	if err != nil || len(due) != 1 || due[0].Path != file || due[0].TitleRecording != takeOnMe {
		t.Fatalf("due %+v %v", due, err)
	}
	if l, err := d.SetLibraryAnalysis(ctx, lib.ID, map[string]*bool{analysis.Fingerprint: &no}); err != nil || len(l.Analysis) != 2 {
		t.Fatalf("library analysis %v %v", l.Analysis, err)
	}
	if due, _ := d.FingerprintDue(ctx, on, 10); len(due) != 0 {
		t.Errorf("due though the library turned it off: %+v", due)
	}
	if l, err := d.SetLibraryAnalysis(ctx, lib.ID, map[string]*bool{analysis.Fingerprint: nil, analysis.PHash: nil}); err != nil || len(l.Analysis) != 0 {
		t.Fatalf("follow the server again %v %v", l.Analysis, err)
	}
	due, err = d.FingerprintDue(ctx, on, 10)
	if err != nil || len(due) != 1 {
		t.Fatalf("due %+v %v", due, err)
	}
	const edit = "5d0f3c1a-2b4e-4f6a-8c9d-0e1f2a3b4c5d" // the fingerprint found another recording
	if err := d.SaveFingerprint(ctx, due[0].VersionID, edit, acoustid.StateMatched); err != nil {
		t.Fatal(err)
	}
	if due, _ := d.FingerprintDue(ctx, on, 10); len(due) != 0 {
		t.Errorf("still due: %+v", due)
	}
	if c, _ := d.FingerprintCounts(ctx); c.Matched != 1 || c.Waiting != 0 {
		t.Errorf("counts %+v", c)
	}

	items := func() []cacheapi.RecordingMark {
		t.Helper()
		its, err := d.CacheItems(ctx)
		if err != nil || len(its) != 1 {
			t.Fatalf("items %v %v", its, err)
		}
		return its[0].Recordings
	}
	if r := items(); len(r) != 0 {
		t.Errorf("no marks yet, sent %v", r)
	}
	// The file's own mark goes out with its fingerprinted recording.
	if _, err := d.Pool.Exec(ctx, `UPDATE versions SET explicit = true WHERE id = $1`, due[0].VersionID); err != nil {
		t.Fatal(err)
	}
	if r := items(); len(r) != 1 || r[0] != (cacheapi.RecordingMark{MBID: edit, Explicit: true}) {
		t.Errorf("own mark sent %v", r)
	}

	// No mark of its own: the cache's mark for its recording applies, and
	// isn't sent back.
	if _, err := d.Pool.Exec(ctx, `UPDATE versions SET explicit = NULL WHERE id = $1`, due[0].VersionID); err != nil {
		t.Fatal(err)
	}
	titleID := mustTitleID(t, d, lib.ID)
	rec := cacheapi.Record{Key: cacheapi.Key{Kind: cacheapi.KindMusicVideo, MBID: takeOnMe}, Status: cacheapi.StatusReady, RecordVersion: 2,
		Details: &cacheapi.Details{Title: "Take On Me", Recordings: []cacheapi.RecordingMark{{MBID: edit, Explicit: true}}}}
	if err := d.ApplyRecord(ctx, titleID, rec); err != nil {
		t.Fatal(err)
	}
	x, err := d.Title(ctx, titleID)
	if err != nil || x.FileRating != catalog.RatingExplicit {
		t.Errorf("shared mark: file rating %q %v", x.FileRating, err)
	}
	if _, explicit, _ := d.VersionTitle(ctx, due[0].VersionID); !explicit {
		t.Error("the file isn't explicit for the gate")
	}
	if r := items(); len(r) != 0 {
		t.Errorf("a shared mark was sent back: %v", r)
	}
	// Its own clean mark wins over the shared one.
	if _, err := d.Pool.Exec(ctx, `UPDATE versions SET explicit = false WHERE id = $1`, due[0].VersionID); err != nil {
		t.Fatal(err)
	}
	if _, explicit, _ := d.VersionTitle(ctx, due[0].VersionID); explicit {
		t.Error("the file's own clean mark didn't win")
	}

	// A changed file is fingerprinted again.
	if err := os.WriteFile(file, []byte("a longer file"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := scanner.Scan(ctx, lib); err != nil {
		t.Fatal(err)
	}
	if due, _ := d.FingerprintDue(ctx, on, 10); len(due) != 1 {
		t.Errorf("changed file not due: %+v", due)
	}
}

func mustTitleID(t *testing.T, d *DB, libraryID int64) int64 {
	t.Helper()
	ts, err := d.LibraryTitles(context.Background(), libraryID)
	if err != nil || len(ts) != 1 {
		t.Fatalf("titles %v %v", ts, err)
	}
	return ts[0].ID
}
