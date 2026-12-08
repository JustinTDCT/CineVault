package scan

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/JustinTDCT/CineVault/internal/catalog"
	"github.com/JustinTDCT/CineVault/internal/mediainfo"
)

// Home videos (Home videos spec): personal videos and adult clips are one
// title per file, found by the file's path in the library, with when it
// was recorded (its tags, else a date in its name), where (personal videos
// only), its folder as an event, and for camera file names (IMG_1234) a
// name made from the date.

// HomeVideo is what a video file in a personal or adult clip library says
// about itself.
type HomeVideo struct {
	// Recorded is the clock as it showed (UTC, no zone); zero when unknown.
	// Precision is time, day, month or year; From is "file" or "name".
	Recorded  time.Time
	Precision string
	From      string
	// Lat and Lon: where (HasGPS); personal videos only.
	Lat, Lon float64
	HasGPS   bool
	Camera   string
	// Folder is its folder inside the library, "/"-separated; "" for the top.
	Folder string
	// CameraNamed: the file name is a camera's, so the title is named by
	// its date.
	CameraNamed bool
	// Title and Description stored inside the file ("" none).
	Title, Description string
}

// HomeVideoStore saves home video details; the database is one.
type HomeVideoStore interface {
	// TitleForPath is the title and edition a file already belongs to.
	TitleForPath(ctx context.Context, path string) (titleID, editionID int64, ok bool, err error)
	// SaveHomeVideo records what the file at path says and names its title
	// (name: the name from the file; locked fields are kept).
	SaveHomeVideo(ctx context.Context, path, name string, year int, h HomeVideo) error
}

// cameraName matches the names cameras and phones give files.
var cameraName = regexp.MustCompile(`(?i)^(?:IMG|VID|MVI|MOV|PXL|DSC[FN]?|DJI|GOPR|G[HXL]\d\d|DCIM|MAH|CLIP|M2U|MTS|PANA|P\d{3}|SAM|HPIM|WP|Screen[ _-]?Recording|Video|Movie)[ _-]?[\d_ .-]*(?:\d+)[ _-]*(?:\(\d+\)|~\d+|[A-Z]{0,3})?$|^[\d _.-]{6,}$|(?i)^Screen[ _-]?Recording\b`)

// IsCameraName says whether a file name (without its extension) is one a
// camera or phone made, not a person: IMG_1234, VID_20190704_143200,
// PXL_20230101_120000123, GOPR0042, GX010042, DJI_0001, 20190704_143200.
func IsCameraName(name string) bool {
	name = strings.TrimSpace(name)
	return name != "" && cameraName.MatchString(name)
}

// dateInName finds a date (and a time) in a file name:
// 20190704_143200, 2019-07-04 14.32.00, 2019_07_04, 20190704.
var dateInName = regexp.MustCompile(`(?:^|[^\d])((?:19|20)\d{2})[-_. ]?(0[1-9]|1[0-2])[-_. ]?(0[1-9]|[12]\d|3[01])(?:[-_ T.]?([01]\d|2[0-3])[-_.:h]?([0-5]\d)(?:[-_.:m]?([0-5]\d)\d{0,3})?)?(?:[^\d]|$)`)

// DateFromName is the date a file name holds, and how exact it is.
func DateFromName(name string) (time.Time, string, bool) {
	m := dateInName.FindStringSubmatch(name)
	if m == nil {
		return time.Time{}, "", false
	}
	n := func(s string) int { v, _ := strconv.Atoi(s); return v }
	y, mo, d := n(m[1]), n(m[2]), n(m[3])
	t := time.Date(y, time.Month(mo), d, 0, 0, 0, 0, time.UTC)
	if t.Day() != d || t.After(time.Now().AddDate(0, 0, 2)) {
		return time.Time{}, "", false // 31 Feb, or the future
	}
	if m[4] == "" {
		return t, "day", true
	}
	return time.Date(y, time.Month(mo), d, n(m[4]), n(m[5]), n(m[6]), 0, time.UTC), "time", true
}

// RecordedName is how a camera-named video is named: "4 Jul 2019, 2:32 pm",
// "4 Jul 2019", "July 2019" or "2019".
func RecordedName(t time.Time, precision string) string {
	switch precision {
	case "year":
		return t.Format("2006")
	case "month":
		return t.Format("January 2006")
	case "day":
		return t.Format("2 Jan 2006")
	}
	return t.Format("2 Jan 2006, 3:04 pm")
}

// junkTitle matches titles encoders and cameras write that say nothing.
var junkTitle = regexp.MustCompile(`(?i)^(?:gopro|dji|lavf|lavc|handbrake|core media|isomedia|apple|samsung|sony|canon|nikon|panasonic|ambarella|mainconcept|x264|x265|ffmpeg|video|movie|untitled|vid|clip|default|mp4|avc|hevc|h\.?26[45])(?:\b|\d)|^[\d\s_.:-]*$`)

func usefulTag(v string) string {
	v = strings.TrimSpace(v)
	if v == "" || junkTitle.MatchString(v) || len([]rune(v)) > 2000 {
		return ""
	}
	return v
}

// ReadHomeVideo is what a video in a personal (personal true) or adult clip
// library says: dates only when dates are on, places only for personal
// videos, camera names only for personal videos.
func ReadHomeVideo(root, path string, mi mediainfo.Info, personal, dates bool) HomeVideo {
	var h HomeVideo
	rel, err := filepath.Rel(root, path)
	if err != nil || strings.HasPrefix(rel, "..") {
		rel = filepath.Base(path)
	}
	if dir := filepath.ToSlash(filepath.Dir(rel)); dir != "." {
		h.Folder = dir
	}
	name := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	// What the file's tags say, the way phones write them (Pictures' reader,
	// without the modified-time fallback).
	p := VideoPicture(path, mi, time.Time{})
	if dates {
		if !p.TakenFromFile && !p.Taken.IsZero() {
			h.Recorded, h.Precision, h.From = p.Taken, "time", "file"
		} else if t, precision, ok := DateFromName(name); ok {
			h.Recorded, h.Precision, h.From = t, precision, "name"
		}
	}
	if personal {
		if p.HasGPS {
			h.Lat, h.Lon, h.HasGPS = p.Lat, p.Lon, true
		}
		h.Camera = strings.TrimSpace(strings.TrimSpace(p.Make) + " " + strings.TrimSpace(p.Model))
		if p.Make != "" && strings.HasPrefix(strings.ToLower(p.Model), strings.ToLower(p.Make)) {
			h.Camera = strings.TrimSpace(p.Model)
		}
		h.CameraNamed = IsCameraName(name)
	}
	h.Title = usefulTag(mi.Tag("title", "com.apple.quicktime.title"))
	h.Description = usefulTag(mi.Tag("description", "com.apple.quicktime.description", "synopsis", "comment"))
	return h
}

// homeVideoName is a home video's name: a title stored in the file, else
// for a camera name its recorded date (or the file name when there's
// none), else what the file name says.
func homeVideoName(h HomeVideo, parsed string, file string) string {
	switch {
	case h.Title != "":
		return h.Title
	case h.CameraNamed && !h.Recorded.IsZero():
		return RecordedName(h.Recorded, h.Precision)
	case h.CameraNamed || parsed == "":
		return file
	}
	return parsed
}

// addHomeVideoFile records a personal video or adult clip: one title per
// file, found by its path in the library (two VID_0001.mp4 in different
// folders stay apart); a file already in the library keeps its title.
func (s Scanner) addHomeVideoFile(ctx context.Context, lib catalog.Library, root string, types []catalog.EditionType, defaultEdition, path string, size int64) error {
	hs, ok := s.Store.(HomeVideoStore)
	if !ok {
		return s.addFile(ctx, lib, root, types, defaultEdition, path, size)
	}
	info, err := s.Prober.Probe(ctx, path)
	if err != nil {
		return err
	}
	fp, err := Fingerprint(path)
	if err != nil {
		return fmt.Errorf("fingerprint: %w", describeErr(err))
	}
	// Dates are always kept (the home_videos view hides them when the
	// library's are off); a camera name follows its date only when they're on.
	h := ReadHomeVideo(root, path, info, lib.TheKind() == catalog.KindPersonal, true)
	named := h
	if !lib.VideoDates {
		named.Recorded = time.Time{}
	}
	file := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	// The file's own name only: a folder is an event, not a film's title
	// ("Christmas 2018/Opening presents.mp4" isn't "Christmas").
	p := ParseName(filepath.Base(path), types, defaultEdition)
	year := p.Year
	if !named.Recorded.IsZero() {
		year = named.Recorded.Year()
	}
	name := homeVideoName(named, p.Title, file)

	_, editionID, known, err := hs.TitleForPath(ctx, path)
	if err != nil {
		return fmt.Errorf("find file: %w", err)
	}
	if !known {
		key := filepath.ToSlash(strings.TrimSuffix(filepath.Join(h.Folder, filepath.Base(path)), filepath.Ext(path)))
		if key == "" {
			return errors.New("could not work out a name from the file")
		}
		titleID, err := s.Store.FindOrCreateTitle(ctx, lib.ID, lib.MediaType, ParsedName{Title: key, SortName: strings.ToLower(name)})
		if err != nil {
			return fmt.Errorf("save title: %w", err)
		}
		if editionID, err = s.Store.FindOrCreateEdition(ctx, titleID, p.EditionTypeID, int(info.DurationSeconds+0.5)); err != nil {
			return fmt.Errorf("save edition: %w", err)
		}
	}
	if err := s.upsert(ctx, editionID, NewVersion{Path: path, SizeBytes: size, Fingerprint: fp, Info: info}); err != nil {
		return fmt.Errorf("save file: %w", err)
	}
	if err := hs.SaveHomeVideo(ctx, path, name, year, h); err != nil {
		return fmt.Errorf("save video details: %w", err)
	}
	return nil
}
