package picture

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func jpegOf(t *testing.T, w, h int, c color.Color) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, c)
		}
	}
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, nil); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// A RAW-like file: a TIFF header, raw data with JPEG-looking bytes in it,
// a thumbnail, and a bigger preview.
func fakeRaw(t *testing.T) []byte {
	var b bytes.Buffer
	b.Write([]byte("II*\x00\x08\x00\x00\x00"))
	b.Write(bytes.Repeat([]byte{0x12, 0xFF, 0xD8, 0xFF, 0x00}, 50)) // false starts
	b.Write(jpegOf(t, 160, 120, color.RGBA{200, 0, 0, 255}))
	b.Write(bytes.Repeat([]byte{0x55}, 1000))
	b.Write(jpegOf(t, 640, 426, color.RGBA{0, 0, 200, 255}))
	b.Write(bytes.Repeat([]byte{0x77}, 1000))
	return b.Bytes()
}

func TestEmbeddedJPEG(t *testing.T) {
	img, err := embeddedJPEG(fakeRaw(t))
	if err != nil {
		t.Fatal(err)
	}
	if b := img.Bounds(); b.Dx() != 640 || b.Dy() != 426 {
		t.Errorf("picked %v, want the 640×426 preview", b)
	}
	if _, err := embeddedJPEG([]byte("II*\x00 no pictures here")); !errors.Is(err, ErrNoPreview) {
		t.Errorf("none: %v", err)
	}
	if !IsRaw("/x/IMG_1.CR3") || IsRaw("/x/a.jpg") || !IsVideo("/x/clip.MOV") || IsVideo("/x/a.heic") {
		t.Error("kinds")
	}
	if !Extensions()[".mov"] || !Extensions()[".nef"] {
		t.Error("the scanner takes clips and RAWs")
	}
}

func TestRenderRaw(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("no ffmpeg")
	}
	dir := t.TempDir()
	raw := filepath.Join(dir, "IMG_1.NEF")
	if err := os.WriteFile(raw, fakeRaw(t), 0o644); err != nil {
		t.Fatal(err)
	}
	r := &Renderer{Dir: filepath.Join(dir, "cache")}
	out, err := r.JPEG(context.Background(), 7, raw, 1, 0, 90)
	if err != nil {
		t.Fatal(err)
	}
	f, _ := os.Open(out)
	defer f.Close()
	cfg, err := jpeg.DecodeConfig(f)
	if err != nil || cfg.Width != 426 || cfg.Height != 640 {
		t.Errorf("rotated preview %dx%d %v", cfg.Width, cfg.Height, err)
	}
	empty := filepath.Join(dir, "IMG_2.CR2")
	os.WriteFile(empty, []byte("II*\x00nothing"), 0o644)
	if _, err := r.JPEG(context.Background(), 8, empty, 1, 185, 0); !errors.Is(err, ErrCantShow) {
		t.Errorf("no preview: %v", err)
	}
}
