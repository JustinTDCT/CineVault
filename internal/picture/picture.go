// Package picture reads what a picture file says about itself: its format,
// size, when it was taken, the camera and where (EXIF), so a Pictures
// library can sort and group them without looking anything up. A picture
// with no date inside falls back to the file's date, and says so.
package picture

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	_ "image/gif"  // DecodeConfig for GIFs
	_ "image/jpeg" // and JPEGs
	_ "image/png"  // and PNGs
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Formats are the picture files scanned, by extension, with the name shown
// for each. Browsers show the first group themselves; the rest are turned
// into JPEGs to be shown.
var Formats = map[string]string{
	".jpg": "JPEG", ".jpeg": "JPEG", ".png": "PNG", ".gif": "GIF", ".webp": "WebP", ".avif": "AVIF",
	".heic": "HEIC", ".heif": "HEIF", ".tif": "TIFF", ".tiff": "TIFF", ".bmp": "BMP",
	".dng": "DNG", ".cr2": "Canon RAW", ".cr3": "Canon RAW", ".nef": "Nikon RAW", ".arw": "Sony RAW",
	".raf": "Fujifilm RAW", ".orf": "Olympus RAW", ".rw2": "Panasonic RAW",
	".nrw": "Nikon RAW", ".srf": "Sony RAW", ".sr2": "Sony RAW", ".pef": "Pentax RAW", ".srw": "Samsung RAW",
}

// VideoFormats are the clips a Pictures library takes too (phone videos;
// Pictures spec, decision 5), by extension.
var VideoFormats = map[string]string{
	".mp4": "MP4 video", ".mov": "MOV video", ".m4v": "M4V video", ".3gp": "3GP video", ".mkv": "MKV video",
	".avi": "AVI video", ".webm": "WebM video", ".mts": "AVCHD video", ".m2ts": "AVCHD video",
}

// IsVideo reports whether a path is a clip a Pictures library takes.
func IsVideo(path string) bool { return VideoFormats[strings.ToLower(filepath.Ext(path))] != "" }

// BrowserFormats are shown as they are; other formats are converted.
var BrowserFormats = map[string]bool{"JPEG": true, "PNG": true, "GIF": true, "WebP": true, "AVIF": true}

// Extensions are Formats' keys, for the scanner.
func Extensions() map[string]bool {
	out := make(map[string]bool, len(Formats)+len(VideoFormats))
	for e := range Formats {
		out[e] = true
	}
	for e := range VideoFormats {
		out[e] = true
	}
	return out
}

// Info is what a picture says about itself.
type Info struct {
	Format string
	// Width and Height as shown (after Orientation); 0 when unknown.
	Width, Height int
	// Taken is when it was taken, as the camera's clock showed it (no time
	// zone). TakenFromFile is true when the picture had no date inside and
	// Taken is the file's modified time instead.
	Taken         time.Time
	TakenFromFile bool
	// Make and Model are the camera's.
	Make, Model string
	// Orientation is EXIF's 1–8 (1: as stored); 0 unknown.
	Orientation int
	// Video: a clip (phone video) in a Pictures library; Raw: a camera RAW
	// file.
	Video, Raw bool
	// Lat and Lon are where it was taken; HasGPS false when it doesn't say.
	Lat, Lon float64
	HasGPS   bool
}

// Camera is "Make Model" without the make said twice ("Canon Canon EOS R5").
func (i Info) Camera() string {
	mk, md := strings.TrimSpace(i.Make), strings.TrimSpace(i.Model)
	if mk != "" && strings.HasPrefix(strings.ToLower(md), strings.ToLower(strings.Fields(mk)[0])) {
		return md
	}
	return strings.TrimSpace(mk + " " + md)
}

// Read reads a picture file's information. A file whose metadata can't be
// read still gets its format and the file's date.
func Read(path string) (Info, error) {
	st, err := os.Stat(path)
	if err != nil {
		return Info{}, err
	}
	info := Info{Format: Formats[strings.ToLower(filepath.Ext(path))], Raw: IsRaw(path)}
	f, err := os.Open(path)
	if err != nil {
		return Info{}, err
	}
	defer f.Close()
	head := make([]byte, 1<<20)
	n, _ := io.ReadFull(f, head)
	head = head[:n]
	if cfg, _, err := image.DecodeConfig(bytes.NewReader(head)); err == nil {
		info.Width, info.Height = cfg.Width, cfg.Height
	}
	if tiff := findTIFF(head); tiff != nil {
		readEXIF(tiff, &info)
	}
	if info.Orientation >= 5 && info.Orientation <= 8 {
		info.Width, info.Height = info.Height, info.Width
	}
	if info.Taken.IsZero() {
		mt := st.ModTime()
		info.Taken = time.Date(mt.Year(), mt.Month(), mt.Day(), mt.Hour(), mt.Minute(), mt.Second(), 0, time.UTC)
		info.TakenFromFile = true
	}
	return info, nil
}

var exifMark = []byte("Exif\x00\x00")

// findTIFF finds the EXIF block (a TIFF header and its IFDs) in the start
// of a file: a TIFF or raw file itself, a JPEG's APP1, a PNG's eXIf chunk,
// or an "Exif" mark anywhere (HEIC, WebP and others).
func findTIFF(b []byte) []byte {
	if isTIFF(b) {
		return b
	}
	if len(b) > 4 && b[0] == 0xFF && b[1] == 0xD8 { // JPEG: walk the segments
		r := bufio.NewReader(bytes.NewReader(b[2:]))
		for {
			var hdr [4]byte
			if _, err := io.ReadFull(r, hdr[:]); err != nil || hdr[0] != 0xFF {
				break
			}
			size := int(binary.BigEndian.Uint16(hdr[2:])) - 2
			if size < 0 {
				break
			}
			seg := make([]byte, size)
			if _, err := io.ReadFull(r, seg); err != nil {
				break
			}
			if hdr[1] == 0xE1 && bytes.HasPrefix(seg, exifMark) {
				return seg[len(exifMark):]
			}
			if hdr[1] == 0xDA { // image data: no EXIF after this
				break
			}
		}
	}
	if bytes.HasPrefix(b, []byte("\x89PNG")) {
		if i := bytes.Index(b, []byte("eXIf")); i >= 4 {
			size := int(binary.BigEndian.Uint32(b[i-4:]))
			if end := i + 4 + size; end <= len(b) {
				return trimExifMark(b[i+4 : end])
			}
		}
	}
	if i := bytes.Index(b, exifMark); i >= 0 && isTIFF(b[i+len(exifMark):]) {
		return b[i+len(exifMark):]
	}
	return nil
}

func trimExifMark(b []byte) []byte { return bytes.TrimPrefix(b, exifMark) }

func isTIFF(b []byte) bool {
	return len(b) >= 8 && (bytes.HasPrefix(b, []byte("II*\x00")) || bytes.HasPrefix(b, []byte("MM\x00*")))
}

// tiffReader reads tags from an EXIF block.
type tiffReader struct {
	b  []byte
	bo binary.ByteOrder
}

type entry struct {
	tag, typ uint16
	count    uint32
	value    []byte // the value bytes (inline or at the offset)
}

var typeSize = map[uint16]int{1: 1, 2: 1, 3: 2, 4: 4, 5: 8, 7: 1, 9: 4, 10: 8, 11: 4, 12: 8}

func (t tiffReader) ifd(off uint32) (map[uint16]entry, uint32, error) {
	if int(off)+2 > len(t.b) {
		return nil, 0, errors.New("short")
	}
	n := int(t.bo.Uint16(t.b[off:]))
	out := make(map[uint16]entry, n)
	p := int(off) + 2
	for i := 0; i < n && p+12 <= len(t.b); i, p = i+1, p+12 {
		e := entry{tag: t.bo.Uint16(t.b[p:]), typ: t.bo.Uint16(t.b[p+2:]), count: t.bo.Uint32(t.b[p+4:])}
		size := typeSize[e.typ] * int(e.count)
		if size <= 0 || size > 1<<16 {
			continue
		}
		if size <= 4 {
			e.value = t.b[p+8 : p+8+size]
		} else {
			o := int(t.bo.Uint32(t.b[p+8:]))
			if o < 0 || o+size > len(t.b) {
				continue
			}
			e.value = t.b[o : o+size]
		}
		out[e.tag] = e
	}
	var next uint32
	if p+4 <= len(t.b) {
		next = t.bo.Uint32(t.b[p:])
	}
	return out, next, nil
}

func (t tiffReader) str(e entry) string {
	return strings.TrimSpace(strings.TrimRight(string(e.value), "\x00"))
}

func (t tiffReader) uint(e entry) uint32 {
	switch e.typ {
	case 3:
		return uint32(t.bo.Uint16(e.value))
	case 4, 9:
		return t.bo.Uint32(e.value)
	case 1, 7:
		return uint32(e.value[0])
	}
	return 0
}

func (t tiffReader) rationals(e entry) []float64 {
	if e.typ != 5 && e.typ != 10 {
		return nil
	}
	var out []float64
	for i := 0; i+8 <= len(e.value); i += 8 {
		n, d := t.bo.Uint32(e.value[i:]), t.bo.Uint32(e.value[i+4:])
		if d == 0 {
			out = append(out, math.NaN())
			continue
		}
		out = append(out, float64(n)/float64(d))
	}
	return out
}

func readEXIF(b []byte, info *Info) {
	t := tiffReader{b: b, bo: binary.LittleEndian}
	if b[0] == 'M' {
		t.bo = binary.BigEndian
	}
	ifd0, _, err := t.ifd(t.bo.Uint32(b[4:]))
	if err != nil {
		return
	}
	if e, ok := ifd0[0x010F]; ok {
		info.Make = t.str(e)
	}
	if e, ok := ifd0[0x0110]; ok {
		info.Model = t.str(e)
	}
	if e, ok := ifd0[0x0112]; ok {
		if o := int(t.uint(e)); o >= 1 && o <= 8 {
			info.Orientation = o
		}
	}
	var taken string
	if e, ok := ifd0[0x0132]; ok {
		taken = t.str(e)
	}
	if e, ok := ifd0[0x8769]; ok {
		if exif, _, err := t.ifd(t.uint(e)); err == nil {
			for _, tag := range []uint16{0x9003, 0x9004} { // DateTimeOriginal, DateTimeDigitized
				if e, ok := exif[tag]; ok && t.str(e) != "" {
					taken = t.str(e)
					break
				}
			}
			if info.Width == 0 {
				if w, ok := exif[0xA002]; ok {
					info.Width = int(t.uint(w))
				}
				if h, ok := exif[0xA003]; ok {
					info.Height = int(t.uint(h))
				}
			}
		}
	}
	if tm, ok := exifTime(taken); ok {
		info.Taken = tm
	}
	if e, ok := ifd0[0x8825]; ok {
		if gps, _, err := t.ifd(t.uint(e)); err == nil {
			lat, okLat := degrees(t, gps[2], gps[1])
			lon, okLon := degrees(t, gps[4], gps[3])
			if okLat && okLon && !(lat == 0 && lon == 0) && math.Abs(lat) <= 90 && math.Abs(lon) <= 180 {
				info.Lat, info.Lon, info.HasGPS = lat, lon, true
			}
		}
	}
}

// exifTime reads "2006:01:02 15:04:05" (no time zone); a date of all
// zeros, or one a camera never set (before 1990), isn't a date.
func exifTime(s string) (time.Time, bool) {
	s = strings.TrimSpace(s)
	if len(s) < 19 {
		return time.Time{}, false
	}
	tm, err := time.Parse("2006:01:02 15:04:05", s[:19])
	if err != nil {
		tm, err = time.Parse("2006-01-02 15:04:05", s[:19])
	}
	if err != nil || tm.Year() < 1990 || tm.After(time.Now().Add(48*time.Hour)) {
		return time.Time{}, false
	}
	return tm, true
}

func degrees(t tiffReader, val, ref entry) (float64, bool) {
	r := t.rationals(val)
	if len(r) != 3 || math.IsNaN(r[0]+r[1]+r[2]) {
		return 0, false
	}
	d := r[0] + r[1]/60 + r[2]/3600
	if s := t.str(ref); s == "S" || s == "W" {
		d = -d
	}
	return d, true
}
