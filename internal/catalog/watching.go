package catalog

import "time"

// A person's own marks on titles (the title menu, task 3): watched and
// unwatched, the watchlist, Remove from Continue, and play history.

// FinishedAt is how far through a file counts as finished: where it also
// leaves Continue (InProgress).
const FinishedAt = 0.95

// FinishedFile reports whether saved progress on a file finishes it, by the
// kind of title: books save the fraction read; comics the page (from 0);
// everything else seconds against the file's length. Albums never finish.
func FinishedFile(mediaType string, position, duration float64, pages int) bool {
	switch mediaType {
	case "music":
		return false
	case "book":
		return position >= FinishedAt
	case "comic":
		return pages > 0 && position+1 >= float64(pages)
	}
	return duration > 0 && position/duration >= FinishedAt
}

// MarksWholeTitle reports whether finishing a file marks the whole title
// watched: for a show the file's episodes are marked instead, and an
// audiobook or comic in several files is finished by its last one.
func MarksWholeTitle(mediaType string, lastFile bool) bool {
	switch mediaType {
	case "tv", "music":
		return false
	case "audiobook", "comic":
		return lastFile
	}
	return true
}

// LeavesWatchlistWhenWatched: a watched film drops off the watchlist; a
// show stays, since new episodes come (the owner's choice, 6 Dec).
func LeavesWatchlistWhenWatched(mediaType string) bool { return mediaType != "tv" }

// Play is one sitting in a title's play history.
type Play struct {
	ID        int64  `json:"id"`
	TitleID   int64  `json:"title_id,omitempty"` // 0 when the title is gone
	LibraryID int64  `json:"library_id,omitempty"`
	TitleName string `json:"title_name"`
	MediaType string `json:"media_type,omitempty"`
	// What was played: the edition when the title has more than one, and
	// for a show the episode.
	Edition       string    `json:"edition,omitempty"`
	SeasonNumber  int       `json:"season_number,omitempty"`
	EpisodeNumber int       `json:"episode_number,omitempty"`
	EpisodeName   string    `json:"episode_name,omitempty"`
	UserID        int64     `json:"user_id,omitempty"`
	ViewerName    string    `json:"viewer_name"`
	Source        string    `json:"source"` // household, guest or link
	StartedAt     time.Time `json:"started_at"`
	LastAt        time.Time `json:"last_at"`
	Seconds       float64   `json:"seconds"`
}

// PlayQuery picks plays for a history page: one person's (or everyone's,
// for an admin), one title's or all, newest first, before a time.
type PlayQuery struct {
	TitleID  int64
	Everyone bool
	Before   time.Time
	Limit    int
}
