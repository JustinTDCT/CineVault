package catalog

import "time"

// Home videos (Home videos spec): when a personal video or adult clip was
// recorded, where, and the folder (event) it's in.

// HomeVideo is a title's home video details, as people see them.
type HomeVideo struct {
	// RecordedAt is the clock as it showed (no time zone); nil when
	// unknown or the library's dates are off. Precision: time, day, month
	// or year. From: file (its tags), name (its file name) or hand.
	RecordedAt        *time.Time `json:"recorded_at,omitempty"`
	RecordedPrecision string     `json:"recorded_precision,omitempty"`
	RecordedFrom      string     `json:"recorded_from,omitempty"`
	// Place is the nearest town ("Brighton, England, United Kingdom");
	// personal videos only.
	Place     string   `json:"place,omitempty"`
	Latitude  *float64 `json:"latitude,omitempty"`
	Longitude *float64 `json:"longitude,omitempty"`
	Camera    string   `json:"camera,omitempty"`
	// Folder is its folder in the library ("2019/Beach Trip"); Event its
	// name ("Beach Trip"), "" when it's in the top folder or the library's
	// events are off.
	Folder string `json:"folder,omitempty"`
	Event  string `json:"event,omitempty"`
}

// HomeVideoKind says whether a library kind has home video details.
func HomeVideoKind(kind string) bool { return kind == KindPersonal || kind == KindAdultClip }

// VideoEvent is a folder of videos shown as an event.
type VideoEvent struct {
	Folder string `json:"folder"`
	// Name is the folder's own name; Parent the folders above it.
	Name   string `json:"name"`
	Parent string `json:"parent,omitempty"`
	Count  int    `json:"count"`
	// First and Last recorded dates of its videos, nil when none has one.
	First *time.Time `json:"first,omitempty"`
	Last  *time.Time `json:"last,omitempty"`
	// TitleID is the video whose still stands for it.
	TitleID   int64  `json:"title_id"`
	PosterURL string `json:"poster_url,omitempty"`
}

// VideoEdit is a person's change to home videos' dates and places.
type VideoEdit struct {
	TitleIDs []int64
	// Recorded with its precision, or RecordedReset back to the file's.
	Recorded          *time.Time
	RecordedPrecision string
	RecordedReset     bool
	// Place, PlaceClear (no place) or PlaceReset (the file's).
	Place      *PicturePlace
	PlaceClear bool
	PlaceReset bool
}
