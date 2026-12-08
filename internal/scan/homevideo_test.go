package scan

import (
	"testing"
	"time"

	"github.com/JustinTDCT/CineVault/internal/mediainfo"
)

func TestIsCameraName(t *testing.T) {
	for _, n := range []string{"IMG_1234", "VID_20190704_143200", "PXL_20230101_120000123", "GOPR0042", "GX010042", "DJI_0001",
		"MVI_0001", "DSC01234", "20190704_143200", "2019-07-04 14.32.00", "IMG_1234 (1)", "Screen Recording 2023-01-02 at 10.00.00", "MOV_0012"} {
		if !IsCameraName(n) {
			t.Errorf("%q should be a camera name", n)
		}
	}
	for _, n := range []string{"Christmas 2019", "Beach day with Grandma", "Wedding", "Emma's first steps", "Holiday (2015)"} {
		if IsCameraName(n) {
			t.Errorf("%q is a person's name for it", n)
		}
	}
}

func TestDateFromName(t *testing.T) {
	cases := []struct {
		name, want, precision string
	}{
		{"VID_20190704_143200", "2019-07-04 14:32:00", "time"},
		{"PXL_20230101_120005123", "2023-01-01 12:00:05", "time"},
		{"2019-07-04 Beach", "2019-07-04 00:00:00", "day"},
		{"Screen Recording 2023-01-02 at 10.00.00", "2023-01-02 00:00:00", "day"},
		{"20190704", "2019-07-04 00:00:00", "day"},
		{"2019-07-04 14.32.10", "2019-07-04 14:32:10", "time"},
	}
	for _, c := range cases {
		got, p, ok := DateFromName(c.name)
		if !ok || got.Format("2006-01-02 15:04:05") != c.want || p != c.precision {
			t.Errorf("%q: %v %q %v, want %s %s", c.name, got, p, ok, c.want, c.precision)
		}
	}
	for _, n := range []string{"IMG_1234", "Christmas 2019", "20190231", "GOPR0042", "20991231"} {
		if _, _, ok := DateFromName(n); ok {
			t.Errorf("%q has no date", n)
		}
	}
}

func TestRecordedName(t *testing.T) {
	at := time.Date(2019, 7, 4, 14, 32, 0, 0, time.UTC)
	for p, want := range map[string]string{"time": "4 Jul 2019, 2:32 pm", "day": "4 Jul 2019", "month": "July 2019", "year": "2019"} {
		if got := RecordedName(at, p); got != want {
			t.Errorf("%s: %q, want %q", p, got, want)
		}
	}
}

func TestReadHomeVideo(t *testing.T) {
	phone := mediainfo.Info{Tags: map[string]string{
		"com.apple.quicktime.creationdate":     "2024-07-04T14:30:12-0400",
		"com.apple.quicktime.location.iso6709": "+43.6532-079.3832+076.000/",
		"com.apple.quicktime.make":             "Apple", "com.apple.quicktime.model": "iPhone 15",
		"title": "Lavf60.3.100", "comment": "Fireworks over the lake",
	}}
	h := ReadHomeVideo("/v", "/v/2024/Canada Day/IMG_0042.MOV", phone, true, true)
	if h.Recorded.Format("2006-01-02 15:04") != "2024-07-04 14:30" || h.From != "file" || h.Precision != "time" {
		t.Errorf("date %+v", h)
	}
	if !h.HasGPS || h.Folder != "2024/Canada Day" || !h.CameraNamed || h.Camera != "Apple iPhone 15" {
		t.Errorf("details %+v", h)
	}
	if h.Title != "" || h.Description != "Fireworks over the lake" {
		t.Errorf("an encoder's title doesn't count: %+v", h)
	}
	if n := homeVideoName(h, "IMG 0042", "IMG_0042"); n != "4 Jul 2024, 2:30 pm" {
		t.Errorf("name %q", n)
	}
	// No tags: the name's date; adult clips get no place or camera name.
	h = ReadHomeVideo("/v", "/v/VID_20190704_143200.mp4", mediainfo.Info{Tags: map[string]string{"com.apple.quicktime.location.iso6709": "+43.6-079.3/"}}, false, true)
	if h.From != "name" || h.Recorded.Year() != 2019 || h.HasGPS || h.CameraNamed || h.Folder != "" {
		t.Errorf("clip %+v", h)
	}
	// A title inside the file wins; a person's file name stays.
	h = ReadHomeVideo("/v", "/v/IMG_0001.mp4", mediainfo.Info{Tags: map[string]string{"title": "Emma's first steps"}}, true, true)
	if n := homeVideoName(h, "IMG 0001", "IMG_0001"); n != "Emma's first steps" {
		t.Errorf("tag title %q", n)
	}
	h = ReadHomeVideo("/v", "/v/Christmas morning.mp4", mediainfo.Info{}, true, true)
	if n := homeVideoName(h, "Christmas morning", "Christmas morning"); n != "Christmas morning" || !h.Recorded.IsZero() {
		t.Errorf("person's name %q %+v", n, h)
	}
	// A camera name with no date keeps the file name.
	h = ReadHomeVideo("/v", "/v/GOPR0042.MP4", mediainfo.Info{}, true, true)
	if n := homeVideoName(h, "GOPR0042", "GOPR0042"); n != "GOPR0042" {
		t.Errorf("no date %q", n)
	}
}
