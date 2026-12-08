package scan

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/JustinTDCT/CineVault/internal/catalog"
	"github.com/JustinTDCT/CineVault/internal/mediainfo"
	"github.com/JustinTDCT/CineVault/internal/picture"
)

// PictureStore saves what a picture says about itself (picture_info) and
// names its title after the file; the database is one. Without it,
// pictures are scanned with their sizes only.
type PictureStore interface {
	SavePicture(ctx context.Context, path, name string, p picture.Info) error
}

// addPictureFile records a picture: one title per file, found by its path
// in the library (two IMG_0001.jpg in different folders stay apart) and
// named after the file, with what the file says about itself. Nothing is
// looked up online.
func (s Scanner) addPictureFile(ctx context.Context, lib catalog.Library, root string, _ []catalog.EditionType, defaultEdition, path string, size int64) error {
	var info picture.Info
	var mi mediainfo.Info
	if picture.IsVideo(path) {
		// A clip: what ffprobe says, the date and place phones write.
		if s.Prober == nil {
			return errors.New("can't read videos here (no ffprobe)")
		}
		var err error
		if mi, err = s.Prober.Probe(ctx, path); err != nil {
			return fmt.Errorf("read video: %w", describeErr(err))
		}
		st, err := os.Stat(path)
		if err != nil {
			return err
		}
		info = VideoPicture(path, mi, st.ModTime())
	} else {
		var err error
		if info, err = picture.Read(path); err != nil {
			return fmt.Errorf("read picture: %w", describeErr(err))
		}
		mi = mediainfo.Info{Container: strings.TrimPrefix(strings.ToLower(filepath.Ext(path)), "."), Width: info.Width, Height: info.Height}
	}
	fp, err := Fingerprint(path)
	if err != nil {
		return fmt.Errorf("fingerprint: %w", describeErr(err))
	}
	rel, err := filepath.Rel(root, path)
	if err != nil || strings.HasPrefix(rel, "..") {
		rel = filepath.Base(path)
	}
	rel = filepath.ToSlash(strings.TrimSuffix(rel, filepath.Ext(rel)))
	name := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	titleID, err := s.Store.FindOrCreateTitle(ctx, lib.ID, lib.MediaType, ParsedName{Title: rel, SortName: strings.ToLower(rel)})
	if err != nil {
		return fmt.Errorf("save picture: %w", err)
	}
	editionID, err := s.Store.FindOrCreateEdition(ctx, titleID, defaultEdition, 0)
	if err != nil {
		return fmt.Errorf("save edition: %w", err)
	}
	if err := s.upsert(ctx, editionID, NewVersion{Path: path, SizeBytes: size, Fingerprint: fp, Info: mi}); err != nil {
		return fmt.Errorf("save file: %w", err)
	}
	if ps, ok := s.Store.(PictureStore); ok {
		if err := ps.SavePicture(ctx, path, name, info); err != nil {
			return fmt.Errorf("save picture details: %w", err)
		}
	}
	return nil
}

// iso6709 is the start of an ISO 6709 position: "+43.6532-079.3832+076/".
var iso6709 = regexp.MustCompile(`^([+-]\d+(?:\.\d+)?)([+-]\d+(?:\.\d+)?)`)

// VideoPicture is what a clip in a Pictures library says about itself:
// when it was recorded (the phone's own date with its time zone, else the
// file's creation time, else the file's date), where (ISO 6709), and its
// size the way it plays (turned when the stream says so).
func VideoPicture(path string, mi mediainfo.Info, modified time.Time) picture.Info {
	info := picture.Info{Format: picture.VideoFormats[strings.ToLower(filepath.Ext(path))], Video: true, Width: mi.Width, Height: mi.Height}
	if r := mi.Tag("rotate"); r == "90" || r == "270" || r == "-90" {
		info.Width, info.Height = info.Height, info.Width
	}
	info.Make = mi.Tag("com.apple.quicktime.make", "make")
	info.Model = mi.Tag("com.apple.quicktime.model", "model")
	taken := time.Time{}
	for _, v := range []string{mi.Tag("com.apple.quicktime.creationdate"), mi.Tag("creation_time", "date")} {
		for _, layout := range []string{"2006-01-02T15:04:05-0700", time.RFC3339Nano, "2006-01-02T15:04:05Z", "2006-01-02 15:04:05", "2006-01-02"} {
			if t, err := time.Parse(layout, v); err == nil && t.Year() > 1970 {
				// The clock as it showed (the zone dropped, like EXIF).
				taken = time.Date(t.Year(), t.Month(), t.Day(), t.Hour(), t.Minute(), t.Second(), 0, time.UTC)
				break
			}
		}
		if !taken.IsZero() {
			break
		}
	}
	if taken.IsZero() {
		info.Taken, info.TakenFromFile = time.Date(modified.Year(), modified.Month(), modified.Day(), modified.Hour(), modified.Minute(), modified.Second(), 0, time.UTC), true
	} else {
		info.Taken = taken
	}
	if m := iso6709.FindStringSubmatch(mi.Tag("com.apple.quicktime.location.iso6709", "location", "location-eng")); m != nil {
		lat, e1 := strconv.ParseFloat(m[1], 64)
		lon, e2 := strconv.ParseFloat(m[2], 64)
		if e1 == nil && e2 == nil && lat >= -90 && lat <= 90 && lon >= -180 && lon <= 180 && (lat != 0 || lon != 0) {
			info.Lat, info.Lon, info.HasGPS = lat, lon, true
		}
	}
	return info
}
