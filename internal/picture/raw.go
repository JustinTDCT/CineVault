package picture

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// Camera RAW files can't be shown as they are, but nearly every camera puts
// a JPEG preview inside the RAW, often full size (Pictures spec, decision
// 1). EmbeddedJPEG finds the largest one without knowing the RAW's layout
// (TIFF-based DNG, CR2, NEF, ARW, ORF, RW2, PEF and SRW, Fujifilm's RAF and
// Canon's ISO-BMFF CR3 alike): it looks at every JPEG start in the file,
// keeps those Go's decoder can read, and decodes the biggest.

// RawExtensions are the camera RAW formats.
var RawExtensions = map[string]bool{
	".dng": true, ".cr2": true, ".cr3": true, ".nef": true, ".nrw": true, ".arw": true, ".srf": true, ".sr2": true,
	".raf": true, ".orf": true, ".rw2": true, ".pef": true, ".srw": true,
}

// IsRaw reports whether a path is a camera RAW file.
func IsRaw(path string) bool { return RawExtensions[strings.ToLower(filepath.Ext(path))] }

// ErrNoPreview: the RAW holds no JPEG this server can read.
var ErrNoPreview = errors.New("no preview inside this RAW file")

// maxRawBytes is the largest RAW read whole (a 100-megapixel file is about
// 200 MB).
const maxRawBytes = 400 << 20

// EmbeddedJPEG returns the largest JPEG preview inside a RAW file.
func EmbeddedJPEG(path string) (image.Image, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxRawBytes))
	if err != nil {
		return nil, err
	}
	return embeddedJPEG(data)
}

func embeddedJPEG(data []byte) (image.Image, error) {
	best, bestPixels := -1, 0
	for i := 0; i+4 < len(data); {
		j := bytes.Index(data[i:], []byte{0xFF, 0xD8, 0xFF})
		if j < 0 {
			break
		}
		at := i + j
		i = at + 3
		// A JPEG's next marker after SOI is APPn, DQT, DHT or SOF.
		m := data[at+3]
		if !(m >= 0xE0 && m <= 0xEF) && m != 0xDB && m != 0xC4 && m != 0xC0 && m != 0xC2 && m != 0xFE {
			continue
		}
		cfg, err := jpeg.DecodeConfig(bytes.NewReader(data[at:]))
		if err != nil || cfg.Width < 160 || cfg.Height < 100 {
			continue
		}
		if px := cfg.Width * cfg.Height; px > bestPixels {
			best, bestPixels = at, px
		}
	}
	if best < 0 {
		return nil, ErrNoPreview
	}
	img, err := jpeg.Decode(bytes.NewReader(data[best:]))
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrNoPreview, err)
	}
	return img, nil
}

// writePreview saves a RAW's preview as a JPEG file.
func writePreview(raw, out string) error {
	img, err := EmbeddedJPEG(raw)
	if err != nil {
		return err
	}
	tmp := out + ".tmp"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	if err := jpeg.Encode(f, img, &jpeg.Options{Quality: 92}); err != nil {
		f.Close()
		os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, out)
}
