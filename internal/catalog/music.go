package catalog

import "time"

// Song is one song ready to play: a track and the file chosen for it (Music
// spec).
type Song struct {
	TrackID     int64     `json:"track_id"`
	VersionID   int64     `json:"version_id"`
	TitleID     int64     `json:"title_id"` // the album
	LibraryID   int64     `json:"library_id"`
	Name        string    `json:"name"`
	Artist      string    `json:"artist"`       // the song's, else the album's
	AlbumArtist string    `json:"album_artist"` // the album's
	Album       string    `json:"album"`
	Year        int       `json:"year,omitempty"`
	Disc        int       `json:"disc"`
	Number      int       `json:"number"`
	Seconds     float64   `json:"seconds"`
	PosterURL   string    `json:"poster_url,omitempty"`
	HasPoster   bool      `json:"has_poster,omitempty"`
	Plays       int       `json:"plays,omitempty"` // the person's
	AddedAt     time.Time `json:"added_at"`
}

// Song sorts.
const (
	SongSortName   = "name"
	SongSortArtist = "artist"
	SongSortAlbum  = "album"
	SongSortYear   = "year"
	SongSortAdded  = "added"
	SongSortLength = "length"
	SongSortPlays  = "plays"
	SongSortRandom = "random"
)

// SongQuery picks songs.
type SongQuery struct {
	LibraryID int64
	TitleID   int64   // one album; 0 any
	TrackIDs  []int64 // these songs (a playlist), in this order
	Artist    string  // album artist or song artist, any case; "" any
	Search    string  // in name, artist or album
	Sort      string
	Desc      bool
	Offset    int
	Limit     int
	UserID    int64 // whose plays
	Access    TitleFilter
	// ExplicitOK: songs marked explicit may be listed.
	ExplicitOK bool
}

// ArtistInfo is what's known about an artist beyond their albums.
type ArtistInfo struct {
	ID          int64      `json:"id"`
	Name        string     `json:"name"`
	MBID        string     `json:"musicbrainz_id,omitempty"`
	Wikidata    string     `json:"wikidata_id,omitempty"`
	Bio         string     `json:"bio,omitempty"`
	BioURL      string     `json:"bio_url,omitempty"`
	PhotoFrom   string     `json:"photo_from,omitempty"`
	PhotoPath   string     `json:"-"`
	PhotoURL    string     `json:"photo_url,omitempty"`
	LookedUpAt  *time.Time `json:"looked_up_at,omitempty"`
	LookupError string     `json:"lookup_error,omitempty"`
}

// ArtistAlbum is one of an artist's albums on their page.
type ArtistAlbum struct {
	Title       Title  `json:"title"`
	ReleaseType string `json:"release_type,omitempty"`
	Songs       int    `json:"songs"`
}

// AlbumToFill is an album whose type isn't known yet.
type AlbumToFill struct {
	TitleID          int64
	MBReleaseGroupID string
}

// Playlist scopes are the channel ones: ChannelPersonal, ChannelShared,
// ChannelServer.

// Playlist is a list of songs (Music spec, decision 2).
type Playlist struct {
	ID          int64     `json:"id"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	OwnerID     int64     `json:"owner_id,omitempty"`
	OwnerName   string    `json:"owner_name,omitempty"`
	Scope       string    `json:"scope"`
	ShareWith   string    `json:"share_with"`
	Picks       []int64   `json:"picks"`
	Member      string    `json:"-"` // the person's: "added", "hidden" or ""
	Songs       int       `json:"songs"`
	Seconds     float64   `json:"seconds"`
	Covers      []string  `json:"covers,omitempty"` // up to 4 album covers (poster URLs)
	CoverIDs    []int64   `json:"cover_ids,omitempty"`
	UpdatedAt   time.Time `json:"updated_at"`
	// For the person.
	Mine     bool `json:"mine"`
	Editable bool `json:"editable"`
	Added    bool `json:"added,omitempty"`
	Hidden   bool `json:"hidden,omitempty"`
}

// PlaylistItem is one entry of a playlist: its place and its song.
type PlaylistItem struct {
	ID      int64 `json:"id"`
	TrackID int64 `json:"track_id"`
	Song    *Song `json:"song,omitempty"` // nil when the person can't play it here
}

// PlaylistEdit is what's set on a playlist.
type PlaylistEdit struct {
	Name        string
	Description string
	OwnerID     int64 // 0: server-wide
	Scope       string
	ShareWith   string
	Picks       []int64
}
