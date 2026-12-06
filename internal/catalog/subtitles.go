package catalog

import "time"

// SubtitleTarget is a file the subtitle job can look up: a movie, or an
// episode of a show, matched on TMDb.
type SubtitleTarget struct {
	VersionID int64
	Path      string
	Size      int64
	// Languages wanted for its library (the library's own or the server's).
	Languages []string
	Movie     bool
	TMDbID    int // the movie, or the show
	IMDbID    string
	Season    int
	Episode   int
}

// SubtitleDownload is a subtitle downloaded for a file.
type SubtitleDownload struct {
	ID        int64     `json:"id"`
	VersionID int64     `json:"version_id"`
	Language  string    `json:"language"`
	Forced    bool      `json:"forced"`
	SDH       bool      `json:"sdh"`
	CacheID   string    `json:"cache_id"`
	Release   string    `json:"release"`
	Score     int       `json:"score"`
	HashMatch bool      `json:"hash_match"`
	Path      string    `json:"-"`
	ShiftMS   int       `json:"shift_ms"`
	ByHand    bool      `json:"by_hand"`
	CreatedAt time.Time `json:"created_at"`
}

// Subtitle want states.
const (
	SubtitlePresent = "present"
	SubtitleMissing = "missing"
	SubtitleGaveUp  = "gave_up"
)

// SubtitleWant is what the job knows about one file and language.
type SubtitleWant struct {
	VersionID   int64
	Language    string
	Forced      bool
	State       string
	Tries       int
	NextAt      *time.Time
	CheckedSize int64
	LastError   string
}

// SubtitleCounts is how the job stands, for Settings → Subtitles.
type SubtitleCounts struct {
	Downloaded      int `json:"downloaded"`
	DownloadedToday int `json:"downloaded_today"`
	Waiting         int `json:"waiting"`  // missing, to search again
	GaveUp          int `json:"gave_up"`  // not found after every try
	ToCheck         int `json:"to_check"` // files not looked at yet
}
