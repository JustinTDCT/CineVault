package db

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/JustinTDCT/CineVault/internal/catalog"
	"github.com/JustinTDCT/CineVault/internal/mediainfo"
	"github.com/JustinTDCT/CineVault/internal/scan"
)

// clipProber answers for phone clips: a length, a date with its zone, a
// place.
type clipProber struct{}

func (clipProber) Probe(_ context.Context, path string) (mediainfo.Info, error) {
	return mediainfo.Info{Container: "mov", VideoCodec: "hevc", Width: 1920, Height: 1080, DurationSeconds: 12.5,
		Tags: map[string]string{"rotate": "90", "com.apple.quicktime.creationdate": "2024-07-04T14:30:12-0400",
			"com.apple.quicktime.location.iso6709": "+43.6532-079.3832+076.000/"}}, nil
}

// Pictures phase 2: a RAW and JPEG pair is one picture; a clip with its
// date and place; edits kept apart from the files; the map's points.
func TestIntegrationPicturesPhase2(t *testing.T) {
	d := testDatabase(t)
	ctx := context.Background()
	if _, err := d.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	jpg, _ := os.ReadFile(filepath.Join("..", "picture", "testdata", "camera.jpg"))
	os.MkdirAll(filepath.Join(root, "Trip"), 0o755)
	os.WriteFile(filepath.Join(root, "Trip", "IMG_0001.JPG"), jpg, 0o644)
	os.WriteFile(filepath.Join(root, "Trip", "IMG_0001.CR2"), append([]byte("II*\x00\x08\x00\x00\x00"), jpg...), 0o644)
	os.WriteFile(filepath.Join(root, "Trip", "IMG_0002.MOV"), []byte("clip"), 0o644)
	lib, err := d.CreateLibrary(ctx, catalog.Library{Name: "Pictures", MediaType: "picture", Paths: []string{root}})
	if err != nil {
		t.Fatal(err)
	}
	if res, err := (scan.Scanner{Store: d, Prober: clipProber{}}).Scan(ctx, lib); err != nil || len(res.Errors) != 0 {
		t.Fatalf("scan %+v %v", res, err)
	}
	ps, total, err := d.Pictures(ctx, lib.ID, "name", true, 0, 50, catalog.TitleFilter{})
	if err != nil || total != 2 || len(ps) != 2 {
		t.Fatalf("pictures %d %+v %v", total, ps, err)
	}
	pair, clip := ps[0], ps[1]
	if pair.Format != "JPEG" || len(pair.Files) != 1 || pair.Files[0].Format != "Canon RAW" {
		t.Errorf("pair %+v", pair)
	}
	if !clip.Video || clip.DurationSeconds != 12.5 || clip.Width != 1080 || clip.TakenAt.Hour() != 14 || clip.Place == "" {
		t.Errorf("clip %+v", clip)
	}
	if f, err := d.PictureFile(ctx, clip.VersionID); err != nil || !f.Video {
		t.Errorf("clip file %+v %v", f, err)
	}

	// Edits: only in libraries the person may change.
	day := time.Date(1985, 7, 1, 0, 0, 0, 0, time.UTC)
	if n, _ := d.EditPictures(ctx, catalog.PictureEdit{TitleIDs: []int64{pair.TitleID}, Taken: &day, TakenPrecision: "year"}, []int64{lib.ID + 99}); n != 0 {
		t.Errorf("another library's edit changed %d", n)
	}
	n, err := d.EditPictures(ctx, catalog.PictureEdit{TitleIDs: []int64{pair.TitleID, clip.TitleID}, Taken: &day, TakenPrecision: "year",
		Place: &catalog.PicturePlace{City: "Halifax", Region: "Nova Scotia", Country: "Canada", CountryCode: "CA", Lat: 44.65, Lon: -63.57}, Rotate: 90}, []int64{lib.ID})
	if err != nil || n != 2 {
		t.Fatalf("edit %d %v", n, err)
	}
	ps, _, _ = d.Pictures(ctx, lib.ID, "taken", false, 0, 50, catalog.TitleFilter{})
	for _, p := range ps {
		if !p.Edited || p.TakenAt.Year() != 1985 || p.TakenPrecision != "year" || p.Group != "1985" || p.Place != "Halifax, Nova Scotia, Canada" || p.Rotate != 90 || p.TakenFromFile {
			t.Errorf("edited %+v", p)
		}
	}
	if f, _ := d.PictureFile(ctx, pair.VersionID); f.Rotate != 90 {
		t.Errorf("file rotate %d", f.Rotate)
	}
	// A rescan keeps them.
	(scan.Scanner{Store: d, Prober: clipProber{}}).Scan(ctx, lib)
	if ps, _, _ := d.Pictures(ctx, lib.ID, "taken", false, 0, 50, catalog.TitleFilter{}); ps[0].TakenAt.Year() != 1985 {
		t.Error("rescan undid the edit")
	}
	pts, err := d.PicturePoints(ctx, lib.ID, catalog.TitleFilter{})
	if err != nil || len(pts) != 2 || pts[0].Lat != 44.65 {
		t.Errorf("points %+v %v", pts, err)
	}
	// Back to the files: the clip's own date and place; no place for the pair.
	d.EditPictures(ctx, catalog.PictureEdit{TitleIDs: []int64{clip.TitleID}, TakenReset: true, PlaceReset: true, Rotate: -90}, []int64{lib.ID})
	d.EditPictures(ctx, catalog.PictureEdit{TitleIDs: []int64{pair.TitleID}, PlaceClear: true}, []int64{lib.ID})
	ps, _, _ = d.Pictures(ctx, lib.ID, "name", true, 0, 50, catalog.TitleFilter{})
	if ps[1].Edited || ps[1].TakenAt.Year() != 2024 || ps[1].Place == "Halifax, Nova Scotia, Canada" {
		t.Errorf("clip back to its file %+v", ps[1])
	}
	if ps[0].Place != "" || ps[0].Latitude != nil {
		t.Errorf("pair without a place %+v", ps[0])
	}
	if pts, _ := d.PicturePoints(ctx, lib.ID, catalog.TitleFilter{}); len(pts) != 1 {
		t.Errorf("points after %d", len(pts))
	}
	if l, err := d.SetLibraryUploadFolder(ctx, lib.ID, root+"/Uploads"); err != nil || l.UploadFolder != root+"/Uploads" {
		t.Errorf("upload folder %+v %v", l.UploadFolder, err)
	}
}
