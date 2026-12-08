package db

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/JustinTDCT/CineVault/internal/catalog"
	"github.com/JustinTDCT/CineVault/internal/mediainfo"
	"github.com/JustinTDCT/CineVault/internal/scan"
)

// homeProber answers like a phone for IMG_ files, with a title for the
// tagged one, and nothing for the rest.
type homeProber struct{}

func (homeProber) Probe(_ context.Context, path string) (mediainfo.Info, error) {
	i := mediainfo.Info{Container: "mov", VideoCodec: "h264", Width: 1920, Height: 1080, DurationSeconds: 30, Tags: map[string]string{}}
	base := filepath.Base(path)
	switch {
	case strings.HasPrefix(base, "IMG_"):
		i.Tags["com.apple.quicktime.creationdate"] = "2024-07-04T14:30:12-0400"
		i.Tags["com.apple.quicktime.location.iso6709"] = "+43.6532-079.3832+076.000/"
		i.Tags["comment"] = "Fireworks"
	case strings.HasPrefix(base, "Tagged"):
		i.Tags["title"] = "Emma's first steps"
	}
	return i, nil
}

// Home videos (migration 0055): recorded dates from tags and names, one
// title per file, events from folders, hand edits kept through rescans,
// the switches and the Recommended rows.
func TestIntegrationHomeVideos(t *testing.T) {
	d := testDatabase(t)
	ctx := context.Background()
	if _, err := d.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	files := []string{"2024/Canada Day/IMG_0042.MOV", "Beach/VID_20190704_143200.mp4", "Beach/Tagged.mp4",
		"A/VID_0001.mp4", "B/VID_0001.mp4", "Christmas morning.mp4", "Old/Birthday.mp4", "Party 2010/Opening presents.mp4"}
	for _, f := range files {
		p := filepath.Join(root, f)
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(f), 0o644)
	}
	lib, err := d.CreateLibrary(ctx, catalog.Library{Name: "Home", MediaType: "movie", Kind: catalog.KindPersonal, Paths: []string{root}})
	if err != nil || !lib.VideoEvents || !lib.VideoDates {
		t.Fatalf("library %+v %v", lib, err)
	}
	// A file an earlier scan already made a title for keeps it.
	old, _ := d.FindOrCreateTitle(ctx, lib.ID, "movie", scan.ParsedName{Title: "Birthday", SortName: "birthday"})
	ed, _ := d.FindOrCreateEdition(ctx, old, "theatrical", 30)
	if err := d.UpsertVersion(ctx, ed, scan.NewVersion{Path: filepath.Join(root, "Old/Birthday.mp4"), SizeBytes: 1, Fingerprint: "x"}); err != nil {
		t.Fatal(err)
	}

	sc := scan.Scanner{Store: d, Prober: homeProber{}}
	if res, err := sc.Scan(ctx, lib); err != nil || len(res.Errors) != 0 {
		t.Fatalf("scan %+v %v", res, err)
	}
	all, err := d.LibraryTitles(ctx, lib.ID)
	if err != nil || len(all) != 8 {
		t.Fatalf("titles %d %v", len(all), err)
	}
	by := map[string]catalog.Title{}
	for _, ti := range all {
		by[ti.Name] = ti
		if ti.HomeVideo == nil {
			t.Fatalf("%s has no home video details", ti.Name)
		}
	}
	phone, ok := by["4 Jul 2024, 2:30 pm"]
	if !ok || phone.HomeVideo.RecordedFrom != "file" || phone.HomeVideo.Place == "" || phone.HomeVideo.Event != "Canada Day" ||
		phone.Year != 2024 || phone.Overview != "Fireworks" {
		t.Errorf("phone video %+v %+v", phone, phone.HomeVideo)
	}
	if v, ok := by["4 Jul 2019, 2:32 pm"]; !ok || v.HomeVideo.RecordedFrom != "name" || v.HomeVideo.Event != "Beach" {
		t.Errorf("named by date: %v %+v", ok, v.HomeVideo)
	}
	if _, ok := by["Opening presents"]; !ok {
		t.Error("named from the file, not its folder")
	}
	if _, ok := by["Emma's first steps"]; !ok {
		t.Error("a title inside the file wins")
	}
	if n := 0; true {
		for _, ti := range all {
			if ti.Name == "VID_0001" {
				n++
			}
		}
		if n != 2 {
			t.Errorf("two VID_0001 in different folders stay apart: %d", n)
		}
	}
	if b, ok := by["Birthday"]; !ok || b.ID != old || b.HomeVideo.Event != "Old" {
		t.Errorf("the earlier title is kept: %+v", b)
	}
	if c := by["Christmas morning"]; c.HomeVideo.Event != "" || c.HomeVideo.RecordedAt != nil {
		t.Errorf("loose video %+v", c.HomeVideo)
	}

	// Events, newest first; one event's videos.
	evs, err := d.VideoEvents(ctx, lib.ID, catalog.TitleFilter{})
	if err != nil || len(evs) != 6 || evs[0].Name != "Canada Day" || evs[0].Parent != "2024" || evs[1].Name != "Beach" || evs[1].Count != 2 || evs[0].PosterURL == "" {
		t.Fatalf("events %+v %v", evs, err)
	}
	beach, err := d.EventTitles(ctx, lib.ID, "Beach", catalog.TitleFilter{})
	if err != nil || len(beach) != 2 || beach[0].Name != "4 Jul 2019, 2:32 pm" {
		t.Errorf("beach %+v %v", beach, err)
	}

	// Sorted by date recorded.
	page, _, err := d.BrowseTitles(ctx, lib.ID, catalog.BrowseQuery{Sort: catalog.SortRecorded, Desc: true, Limit: 10})
	if err != nil || len(page) != 8 || page[0].ID != phone.ID {
		t.Errorf("by recorded %v", err)
	}

	// A date fixed by hand renames a camera-named video, and survives a rescan.
	vid1 := beach[0].ID
	if n, err := d.EditVideos(ctx, catalog.VideoEdit{TitleIDs: []int64{vid1, old}, Recorded: ptrTime(time.Date(1999, 12, 25, 0, 0, 0, 0, time.UTC)), RecordedPrecision: "day"},
		[]int64{lib.ID}); err != nil || n != 2 {
		t.Fatalf("edit %d %v", n, err)
	}
	if _, err := sc.Scan(ctx, lib); err != nil {
		t.Fatal(err)
	}
	got, _ := d.TitlesInOrder(ctx, []int64{vid1, old})
	if got[0].Name != "25 Dec 1999" || got[0].Year != 1999 || got[0].HomeVideo.RecordedFrom != "hand" || got[1].Name != "Birthday" || got[1].Year != 1999 {
		t.Errorf("after edit and rescan %q %d %+v / %q", got[0].Name, got[0].Year, got[0].HomeVideo, got[1].Name)
	}
	// Recommended: On this day finds it on Christmas only; Recently recorded.
	rec, err := d.RecHomeVideos(ctx, lib.ID, catalog.RecRecorded, 10, catalog.TitleFilter{})
	if err != nil || len(rec) != 3 || rec[0].ID != phone.ID {
		t.Errorf("recently recorded %d %v", len(rec), err)
	}
	if _, err := d.RecHomeVideos(ctx, lib.ID, catalog.RecThisDay, 10, catalog.TitleFilter{}); err != nil {
		t.Error(err)
	}
	// Reset goes back to the file's date and name.
	if _, err := d.EditVideos(ctx, catalog.VideoEdit{TitleIDs: []int64{vid1}, RecordedReset: true}, []int64{lib.ID}); err != nil {
		t.Fatal(err)
	}
	got, _ = d.TitlesInOrder(ctx, []int64{vid1})
	if got[0].Name != "4 Jul 2019, 2:32 pm" || got[0].HomeVideo.RecordedFrom != "name" {
		t.Errorf("reset %q %+v", got[0].Name, got[0].HomeVideo)
	}
	// Other libraries' titles aren't touched.
	if n, _ := d.EditVideos(ctx, catalog.VideoEdit{TitleIDs: []int64{vid1}, RecordedReset: true}, []int64{lib.ID + 99}); n != 0 {
		t.Error("edited outside the allowed libraries")
	}

	// Switches: dates off hides them; events off is the server's to refuse.
	f, tr := false, true
	l2, err := d.SetLibraryVideoSwitches(ctx, lib.ID, &tr, &f)
	if err != nil || l2.VideoDates || !l2.VideoEvents {
		t.Fatalf("switches %+v %v", l2, err)
	}
	got, _ = d.TitlesInOrder(ctx, []int64{phone.ID})
	if got[0].HomeVideo.RecordedAt != nil {
		t.Error("dates are off")
	}
	var reread int
	d.Pool.QueryRow(ctx, `SELECT count(*) FROM versions WHERE read_version = 0`).Scan(&reread)
	if reread != 8 {
		t.Errorf("turning dates off reads the files again: %d", reread)
	}
	if _, err := sc.Scan(ctx, l2); err != nil {
		t.Fatal(err)
	}
	got, _ = d.TitlesInOrder(ctx, []int64{phone.ID})
	if got[0].Name != "IMG_0042" {
		t.Errorf("with dates off a camera name stays the file's: %q", got[0].Name)
	}
}

func ptrTime(t time.Time) *time.Time { return &t }
