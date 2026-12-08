package picture

import (
	"context"
	"errors"
	"image"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestRead(t *testing.T) {
	cam, err := Read("testdata/camera.jpg")
	if err != nil {
		t.Fatal(err)
	}
	// Taken in portrait (orientation 6): stored 64×32, shown 32×64.
	if cam.Format != "JPEG" || cam.Width != 32 || cam.Height != 64 || cam.Orientation != 6 {
		t.Errorf("size %+v", cam)
	}
	if !cam.Taken.Equal(time.Date(2024, 7, 14, 18, 32, 5, 0, time.UTC)) || cam.TakenFromFile {
		t.Errorf("taken %v (from file %v): DateTimeOriginal wins over DateTime", cam.Taken, cam.TakenFromFile)
	}
	if cam.Camera() != "Canon EOS R5" {
		t.Errorf("camera %q", cam.Camera())
	}
	if !cam.HasGPS || math.Abs(cam.Lat-43.6532) > 0.001 || math.Abs(cam.Lon+79.3832) > 0.001 {
		t.Errorf("gps %v %v %v", cam.HasGPS, cam.Lat, cam.Lon)
	}

	png, err := Read("testdata/dated.png")
	if err != nil || png.Format != "PNG" || png.Width != 20 || png.TakenFromFile || png.Taken.Year() != 2019 || png.HasGPS {
		t.Errorf("png %+v %v", png, err)
	}

	// No date inside: the file's date, marked as such.
	mt := time.Date(2022, 3, 4, 15, 30, 0, 0, time.Local)
	if err := os.Chtimes("testdata/plain.jpg", mt, mt); err != nil {
		t.Fatal(err)
	}
	plain, err := Read("testdata/plain.jpg")
	if err != nil || !plain.TakenFromFile || plain.Taken.Day() != 4 || plain.Taken.Hour() != 15 || plain.Width != 40 || plain.Camera() != "" {
		t.Errorf("plain %+v %v", plain, err)
	}
	if _, err := Read("testdata/missing.jpg"); err == nil {
		t.Error("a missing file reads")
	}
}

func TestDates(t *testing.T) {
	for s, ok := range map[string]bool{
		"2024:07:14 18:32:05":  true,
		"2024-07-14 18:32:05":  true,
		"0000:00:00 00:00:00":  false,
		"1980:01:01 00:00:00":  false, // an unset camera clock
		"2024:07:14":           false,
		"2024:07:14 18:32:05Z": true,
	} {
		if _, got := exifTime(s); got != ok {
			t.Errorf("%q: %v", s, got)
		}
	}
	if (Info{Make: "NIKON CORPORATION", Model: "NIKON D850"}).Camera() != "NIKON D850" ||
		(Info{Make: "Apple", Model: "iPhone 15 Pro"}).Camera() != "Apple iPhone 15 Pro" {
		t.Error("camera names")
	}
}

// With ffmpeg: a thumbnail is made once, turned upright, and kept.
func TestRenderer(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("no ffmpeg")
	}
	r := &Renderer{Dir: t.TempDir()}
	ctx := context.Background()
	out, err := r.JPEG(ctx, 7, "testdata/camera.jpg", 6, 16, 0)
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(out)
	if err != nil {
		t.Fatal(err)
	}
	cfg, _, err := image.DecodeConfig(f)
	f.Close()
	// Stored 64×32 with orientation 6: upright it's 32×64, so 8×16 at 16.
	if err != nil || cfg.Width != 8 || cfg.Height != 16 {
		t.Fatalf("thumbnail %dx%d %v", cfg.Width, cfg.Height, err)
	}
	again, err := r.JPEG(ctx, 7, "testdata/camera.jpg", 6, 16, 0)
	if err != nil || again != out {
		t.Errorf("made again: %s %v", again, err)
	}
	bad := filepath.Join(t.TempDir(), "x.cr2")
	os.WriteFile(bad, []byte("not a picture"), 0o644)
	if _, err := r.JPEG(ctx, 8, bad, 0, 16, 0); !errors.Is(err, ErrCantShow) {
		t.Errorf("unreadable: %v", err)
	}
}
