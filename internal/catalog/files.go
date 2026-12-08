package catalog

import (
	"errors"
	"time"
)

// Moving files by hand (editions spec §5): a file's edition set, a file
// moved into another title or split off into its own, and two titles that
// are the same film merged. Each change can be undone.

// MediaTypesWithFileMoves are the media types whose files can be moved:
// one file per copy, with no episodes, tracks or chapters to carry along.
var MediaTypesWithFileMoves = map[string]bool{"movie": true, "musicvideo": true}

// MoveRefused is a move that can't be made, with the reason in plain words.
type MoveRefused struct{ Reason string }

func (e MoveRefused) Error() string { return e.Reason }

// ErrMoveRefused matches any MoveRefused with errors.Is.
var ErrMoveRefused = errors.New("move refused")

// Is lets errors.Is(err, ErrMoveRefused) find a MoveRefused.
func (e MoveRefused) Is(target error) bool { return target == ErrMoveRefused }

// MoveRequest is one change to where files are filed.
type MoveRequest struct {
	// TitleID is the title the files are in now.
	TitleID int64
	// VersionIDs are the files to move; none means all of the title's
	// files (a merge).
	VersionIDs []int64
	// IntoTitleID is where they go: TitleID itself to change only their
	// edition, another title in the same library, or 0 for a new title of
	// their own (a split).
	IntoTitleID int64
	// EditionTypeID is the edition the files become; "" keeps each file's.
	EditionTypeID string
	// UserID is who made the change; 0 for none.
	UserID int64
}

// MoveResult is a change made: BatchID undoes it, TitleID is where the
// files are now (or, after an undo, where they went back to).
type MoveResult struct {
	BatchID int64 `json:"batch_id,omitempty"`
	TitleID int64 `json:"title_id"`
	// Removed is true when the change emptied the title the files came
	// from and it was removed (merged away).
	Removed bool `json:"removed,omitempty"`
}

// MergeFile is one file of a title offered for merging.
type MergeFile struct {
	VersionID       int64   `json:"version_id"`
	EditionTypeID   string  `json:"edition_type_id"`
	Edition         string  `json:"edition"`
	Label           string  `json:"label,omitempty"`
	DurationSeconds float64 `json:"duration_seconds,omitempty"`
}

// MergeSide is one of the two titles in a merge offer.
type MergeSide struct {
	TitleID int64       `json:"title_id"`
	Name    string      `json:"name"`
	Year    int         `json:"year,omitempty"`
	Files   []MergeFile `json:"files"`
}

// MergeOffer is two titles in one library matched to the same film: Lose's
// files would move into Keep (the title with more files, else the older).
type MergeOffer struct {
	Keep MergeSide `json:"keep"`
	Lose MergeSide `json:"lose"`
}

// MoveTarget is a title a file can be moved into.
type MoveTarget struct {
	TitleID  int64    `json:"title_id"`
	Name     string   `json:"name"`
	Year     int      `json:"year,omitempty"`
	Editions []string `json:"editions"`
}

// Picture is one picture in a Pictures page.
type Picture struct {
	TitleID       int64     `json:"title_id"`
	VersionID     int64     `json:"version_id"`
	Name          string    `json:"name"`
	Folder        string    `json:"folder"`
	Format        string    `json:"format"`
	Width         int       `json:"width,omitempty"`
	Height        int       `json:"height,omitempty"`
	SizeBytes     int64     `json:"size_bytes"`
	TakenAt       time.Time `json:"taken_at"`
	TakenFromFile bool      `json:"taken_from_file,omitempty"`
	Camera        string    `json:"camera,omitempty"`
	Orientation   int       `json:"orientation,omitempty"`
	Latitude      *float64  `json:"latitude,omitempty"`
	Longitude     *float64  `json:"longitude,omitempty"`
	Place         string    `json:"place,omitempty"`
	// Phase 2 (Pictures spec): a clip and its length; the other files of a
	// RAW + JPEG pair (or a Live Photo's clip); a person's turn; whether a
	// person changed it, and how exact its date is ("time", "day",
	// "month", "year").
	Video           bool          `json:"video,omitempty"`
	DurationSeconds float64       `json:"duration_seconds,omitempty"`
	Files           []PictureSide `json:"files,omitempty"`
	Rotate          int           `json:"rotate,omitempty"`
	Edited          bool          `json:"edited,omitempty"`
	TakenPrecision  string        `json:"taken_precision,omitempty"`
	// Group is the heading it's under for the sort asked for: "July 2024",
	// "JPEG", "Toronto, Ontario, Canada", a folder, or a letter.
	Group string `json:"group"`
}

// PictureSide is another file of the same picture (a RAW beside its JPEG).
type PictureSide struct {
	VersionID int64  `json:"version_id"`
	Format    string `json:"format"`
	Video     bool   `json:"video,omitempty"`
}

// PictureEdit is a change a person makes to pictures (Pictures spec,
// decision 3); nil or false parts leave that part alone.
type PictureEdit struct {
	TitleIDs []int64
	// Taken with its precision ("time", "day", "month", "year"), or
	// TakenReset back to the file's.
	Taken          *time.Time
	TakenPrecision string
	TakenReset     bool
	// Place (a town and its position), PlaceClear (no place), or PlaceReset
	// (the file's).
	Place      *PicturePlace
	PlaceClear bool
	PlaceReset bool
	// Rotate turns it this many degrees more (90, -90, 180).
	Rotate int
}

// PicturePlace is a place set by hand.
type PicturePlace struct {
	City        string  `json:"city"`
	Region      string  `json:"region"`
	Country     string  `json:"country"`
	CountryCode string  `json:"country_code"`
	Lat         float64 `json:"lat"`
	Lon         float64 `json:"lon"`
}

// PicturePoint is a geotagged picture on the map.
type PicturePoint struct {
	TitleID   int64     `json:"title_id"`
	VersionID int64     `json:"version_id"`
	Lat       float64   `json:"lat"`
	Lon       float64   `json:"lon"`
	Name      string    `json:"name"`
	TakenAt   time.Time `json:"taken_at"`
	Video     bool      `json:"video,omitempty"`
	Rotate    int       `json:"rotate,omitempty"`
}

// PictureFile is a picture's file and how to show it, for its image.
type PictureFile struct {
	Path        string
	Format      string
	Orientation int
	Rotate      int // a person's turn (degrees clockwise)
	Video       bool
	LibraryID   int64
	TitleID     int64
}
