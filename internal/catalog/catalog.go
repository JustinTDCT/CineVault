// Package catalog holds CineVault's library data types, shared by the database
// layer and the API without tying the API to a database driver.
package catalog

import (
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/JustinTDCT/CineVault/internal/analysis"
	"github.com/JustinTDCT/CineVault/pkg/cacheapi"
)

// MediaTypes are the kinds of content CineVault supports. A library's Kind
// is its media type or, for films, one of the kinds below.
var MediaTypes = []string{"movie", "tv", "music", "musicvideo", "audiobook", "book", "comic", "picture"}

// Library kinds that are films underneath (media type "movie").
const (
	KindPersonal   = "personal"    // personal (home) videos: not looked up online
	KindAdultClip  = "adult_clip"  // adult clips: not looked up, always 18+
	KindAdultMovie = "adult_movie" // adult films: TMDb with its adult titles, always 18+
)

// Kinds are every kind of library, in the order they're offered.
var Kinds = []string{"movie", "tv", "music", "musicvideo", "audiobook", "book", "comic", KindPersonal, KindAdultClip, KindAdultMovie, "picture"}

// KindMediaType is a kind's media type, or "" for no such kind.
func KindMediaType(kind string) string {
	switch kind {
	case KindPersonal, KindAdultClip, KindAdultMovie:
		return "movie"
	}
	if slices.Contains(MediaTypes, kind) {
		return kind
	}
	return ""
}

// AdultKind says whether a kind's titles always count as 18+ (adult clips
// and adult movies): never shown to children or limited accounts, and kept
// out of shared places.
func AdultKind(kind string) bool { return kind == KindAdultClip || kind == KindAdultMovie }

// LookedUpOnline says whether a kind's titles are matched to online sources
// (personal videos, adult clips and pictures aren't).
func LookedUpOnline(kind string) bool {
	return kind != KindPersonal && kind != KindAdultClip && kind != "picture"
}

// PrivateKind says whether a kind's titles stay out of shared places:
// Home's spotlight and Recently added, TMDb collections and the CineVault
// Cache (lookups, sharing and reports).
func PrivateKind(kind string) bool {
	return kind == KindPersonal || kind == "picture" || AdultKind(kind)
}

// AdultAge is the age every title of an adult kind counts as.
const AdultAge = 18

// EditionType is one entry in the Edition List: a fixed edition name such as
// "Director's Cut" (see docs/specs/editions-and-versions.md §4).
type EditionType struct {
	ID          string   `json:"id"`
	DisplayName string   `json:"display_name"`
	ShortLabel  string   `json:"short_label"`
	MediaTypes  []string `json:"media_types"`
	Aliases     []string `json:"aliases"`
	SortOrder   int      `json:"sort_order"`
	IsDefault   bool     `json:"is_default"`
	Builtin     bool     `json:"builtin"`
	Hidden      bool     `json:"hidden"`
}

// AppliesTo reports whether the edition type can be used for the media type.
func (e EditionType) AppliesTo(mediaType string) bool {
	for _, m := range e.MediaTypes {
		if m == mediaType {
			return true
		}
	}
	return false
}

// ValidMediaType reports whether s is a supported media type.
func ValidMediaType(s string) bool {
	for _, m := range MediaTypes {
		if m == s {
			return true
		}
	}
	return false
}

// Errors shared by stores and the API.
var (
	ErrNotFound = errors.New("not found")
	ErrConflict = errors.New("already exists")
)

// Library is a set of folders holding one media type.
type Library struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	MediaType string `json:"media_type"`
	// Kind is the kind of library: its media type, or for films personal,
	// adult_clip or adult_movie (KindPersonal…).
	Kind      string    `json:"kind"`
	Paths     []string  `json:"paths"`
	CreatedAt time.Time `json:"created_at"`
	// PreferLocalMetadata: what the files say (tags, embedded details, file
	// names) wins over lookups, which then only fill empty fields. Off by
	// default: lookups win.
	PreferLocalMetadata bool `json:"prefer_local_metadata"`
	// PosterOverlays is what its posters show (overlay.Layout); null for the
	// default layout of its kind.
	PosterOverlays json.RawMessage `json:"poster_overlays"`
	// RetryNotFoundDays is how often titles that weren't found are looked up
	// again, in days; 0 never. 7 by default.
	RetryNotFoundDays int `json:"retry_not_found_days"`
	// UnratedMinAge is what its titles with no rating count as (0 all
	// ages, 13 for 13+); nil: hidden from accounts with an age limit.
	UnratedMinAge *int `json:"unrated_min_age"`
	// Analysis is which analysis tasks it turns on or off itself; the rest
	// follow the server (Settings → Analysis).
	Analysis analysis.Overrides `json:"analysis"`
	// ScannedAt is when its last whole scan ended; nil before the first.
	ScannedAt *time.Time `json:"scanned_at,omitempty"`
	// OnHome is whether its titles show in Home's Spotlight and Recently
	// added; by default on, except for private kinds (PrivateKind).
	OnHome bool `json:"on_home"`
	// SubtitleLanguages are the languages subtitles are downloaded in for
	// this library (ISO 639-2); nil uses the server's (Settings → Subtitles).
	SubtitleLanguages []string `json:"subtitle_languages"`
	// UploadFolder is where camera uploads into a Pictures library go
	// (scaffold; Pictures spec); "" none.
	UploadFolder string `json:"upload_folder,omitempty"`
	// ReleasedDays is how far back "Recently released" reaches on the
	// library's Recommended tab; 0 is DefaultReleasedDays.
	ReleasedDays int `json:"released_days,omitempty"`
	// VideoEvents and VideoDates (personal videos and adult clips, Home
	// videos spec): folders shown as events, and recorded-on dates read
	// and shown. Both on by default.
	VideoEvents bool `json:"video_events"`
	VideoDates  bool `json:"video_dates"`
	// BookSeries (books and audiobooks, Book series spec): the library
	// shows a Series tab. On by default.
	BookSeries bool `json:"book_series"`
}

// DefaultReleasedDays is a library's "Recently released" window.
const DefaultReleasedDays = 30

// ReleasedWindow is the library's "Recently released" window in days.
func (l Library) ReleasedWindow() int {
	if l.ReleasedDays > 0 {
		return l.ReleasedDays
	}
	return DefaultReleasedDays
}

// TheKind is the library's kind, its media type when not set.
func (l Library) TheKind() string {
	if l.Kind != "" {
		return l.Kind
	}
	return l.MediaType
}

// LibrarySpace is the space a library's files use, as of its last scan
// (GET /api/libraries/usage). Missing files aren't counted.
type LibrarySpace struct {
	LibraryID int64 `json:"library_id"`
	// Titles with at least one file present: movies, shows, albums, books.
	Titles int   `json:"titles"`
	Files  int   `json:"files"`
	Bytes  int64 `json:"bytes"`
	// SharedBytes is how much of Bytes is files another library has too
	// (the same file by another path), so it's counted once in the total.
	SharedBytes int64      `json:"shared_bytes"`
	ScannedAt   *time.Time `json:"scanned_at,omitempty"`
}

// SpaceUsed is every library's space, and the total with each file once.
type SpaceUsed struct {
	Libraries []LibrarySpace `json:"libraries"`
	Files     int            `json:"files"`
	Bytes     int64          `json:"bytes"`
}

// Title is one work (a movie, show, album...) with its editions.
type Title struct {
	ID        int64  `json:"id"`
	LibraryID int64  `json:"library_id"`
	MediaType string `json:"media_type"`
	Name      string `json:"name"`
	SortName  string `json:"sort_name"`
	Year      int    `json:"year,omitempty"`
	TMDbID    int    `json:"tmdb_id,omitempty"`

	// Metadata from TMDb, filled in once the title is matched.
	OriginalTitle  string `json:"original_title,omitempty"`
	Overview       string `json:"overview,omitempty"`
	Tagline        string `json:"tagline,omitempty"`
	ReleaseDate    string `json:"release_date,omitempty"` // YYYY-MM-DD
	RuntimeMinutes int    `json:"runtime_minutes,omitempty"`
	PosterPath     string `json:"poster_path,omitempty"`
	BackdropPath   string `json:"backdrop_path,omitempty"`
	// PosterCustom and BackdropCustom: a person chose this art (Edit), so
	// lookups and the cache don't change it.
	PosterCustom   bool     `json:"poster_custom,omitempty"`
	BackdropCustom bool     `json:"backdrop_custom,omitempty"`
	PosterURL      string   `json:"poster_url,omitempty"`
	BackdropURL    string   `json:"backdrop_url,omitempty"`
	IMDbID         string   `json:"imdb_id,omitempty"`
	Genres         []string `json:"genres"`
	Rating         float64  `json:"rating,omitempty"`
	CollectionID   int      `json:"collection_tmdb_id,omitempty"`
	CollectionName string   `json:"collection_name,omitempty"`
	// MatchStatus is unmatched, matched, not_found or error.
	MatchStatus string `json:"match_status"`
	MatchError  string `json:"match_error,omitempty"`
	// CacheState is the title's CineVault Cache state: none, pending, cached,
	// not_found or error (cache spec §3). CacheWithdrawn means the cache
	// withdrew its record: show "No longer verified".
	CacheState     string          `json:"cache_state,omitempty"`
	CacheWithdrawn bool            `json:"cache_withdrawn,omitempty"`
	CacheSources   json.RawMessage `json:"cache_sources,omitempty"` // [{id, name, url}]
	// Artist is who performs a music video, or an album's artist.
	Artist string `json:"artist,omitempty"`
	// Albums: a track file whose cover art stands for the album, and how
	// many tracks have files.
	CoverVersionID int64 `json:"cover_version_id,omitempty"`
	TrackCount     int   `json:"track_count,omitempty"`
	// Audiobooks (and later books): series, number in it, and narrator.
	Series      string  `json:"series,omitempty"`
	SeriesIndex float64 `json:"series_index,omitempty"`
	Narrator    string  `json:"narrator,omitempty"`

	// Cast is the top of the bill from TMDb (movies and shows); Directors is a
	// movie's directors or a show's creators.
	Cast      []CastMember `json:"cast,omitempty"`
	Directors []string     `json:"directors,omitempty"`
	// AddedAt is when the title's newest file arrived (Home's "Recently added").
	AddedAt time.Time `json:"added_at"`
	// Progress is where playback or reading stopped; nil when never started.
	Progress *TitleProgress `json:"progress,omitempty"`
	// The person's own marks (watching.go): watched (for a show, every
	// episode with a file, EpisodeCount), how many of those are, and
	// whether it's on their watchlist.
	Watched         bool `json:"watched,omitempty"`
	WatchedEpisodes int  `json:"watched_episodes,omitempty"`
	OnWatchlist     bool `json:"on_watchlist,omitempty"`
	// Music videos: the MusicBrainz recording matched, its album and year,
	// and the CineVault Cache's credits (subscribers only), shown MTV-style
	// as the video plays.
	// CacheExtra is the cache record's extras for subscribers; nil when not
	// subscribed or none (decision 0004).
	CacheExtra *CacheExtra `json:"cache_extra,omitempty"`
	// ContentRatings are each country's age rating from TMDb; ContentRating
	// is the one for the server's rating region, the cache's for a
	// subscriber (set by the API).
	ContentRatings []cacheapi.Rating `json:"content_ratings,omitempty"`
	ContentRating  string            `json:"content_rating,omitempty"`
	// ContentRatingFrom says where ContentRating came from (Rating*From).
	ContentRatingFrom string `json:"content_rating_from,omitempty"`
	// FileRating is what the title's files say: "Explicit" when every file
	// is explicit, "All ages" when every song is marked clean, or the
	// highest ComicInfo age ("17+"); "" when they say nothing.
	FileRating string `json:"file_rating,omitempty"`
	// MinAge is the youngest age its metadata sources say it suits
	// (MinAgeSource: "googlebooks", "openlibrary"); nil when none says.
	MinAge       *int   `json:"min_age,omitempty"`
	MinAgeSource string `json:"min_age_source,omitempty"`
	// LibraryMinAge is what its library's titles with no rating count as.
	LibraryMinAge *int `json:"-"`
	// LibraryKind is its library's kind (Library.Kind): an adult kind's
	// titles are always 18+, and personal videos and adult clips aren't
	// looked up online.
	LibraryKind string `json:"library_kind,omitempty"`
	// HomeVideo: personal videos' and adult clips' recorded date, place and
	// event (Home videos spec); nil for other kinds.
	HomeVideo *HomeVideo    `json:"home_video,omitempty"`
	MBID      string        `json:"mbid,omitempty"`
	Album     string        `json:"album,omitempty"`
	AlbumYear int           `json:"album_year,omitempty"`
	Credits   *TitleCredits `json:"credits,omitempty"`

	// Albums: the MusicBrainz release group; books and audiobooks: the Open
	// Library work; comic series: the Comic Vine volume. Publisher is a comic
	// series' (or a book's) publisher.
	MBReleaseGroupID string `json:"mb_release_group_id,omitempty"`
	OLWorkID         string `json:"ol_work_id,omitempty"`
	ComicVineID      int    `json:"comicvine_id,omitempty"`
	Publisher        string `json:"publisher,omitempty"`
	// Books and audiobooks: exact IDs the files carry, the Google Books
	// volume of a book Open Library doesn't have, and where the match came
	// from ("Open Library", "Google Books", "Audible"), to credit it.
	ASIN          string `json:"asin,omitempty"`
	ISBN          string `json:"isbn,omitempty"`
	GoogleBooksID string `json:"google_books_id,omitempty"`
	MatchSource   string `json:"match_source,omitempty"`
	// EpisodeOrder is a show's episode order when not TMDb's aired one
	// ("tmdb-group:…", "tvdb:dvd").
	EpisodeOrder string `json:"episode_order,omitempty"`

	// Locked means no lookup or cache record changes the title; LockedFields
	// are the fields edited by hand, which are kept the same way.
	Locked       bool     `json:"locked,omitempty"`
	LockedFields []string `json:"locked_fields"`

	// For TV shows: how many seasons and episodes have files.
	SeasonCount  int `json:"season_count,omitempty"`
	EpisodeCount int `json:"episode_count,omitempty"`

	// Editions with their versions. A show's editions list no versions here;
	// its files are under its episodes (see Season).
	Editions []Edition `json:"editions"`
}

// Season is one season of a show with its episodes, owned or not.
type Season struct {
	Number    int       `json:"number"` // 0 is Specials
	Name      string    `json:"name,omitempty"`
	Overview  string    `json:"overview,omitempty"`
	PosterURL string    `json:"poster_url,omitempty"`
	AirDate   string    `json:"air_date,omitempty"`
	Episodes  []Episode `json:"episodes"`
}

// Episode is one episode. Versions is empty when the library has no file
// for it, unless it's part of a multi-episode file: then PartOf is the
// episode number whose file holds it.
type Episode struct {
	ID             int64   `json:"id"`
	Season         int     `json:"season"`
	Number         int     `json:"number"`
	Name           string  `json:"name,omitempty"`
	Overview       string  `json:"overview,omitempty"`
	AirDate        string  `json:"air_date,omitempty"`
	RuntimeMinutes int     `json:"runtime_minutes,omitempty"`
	StillURL       string  `json:"still_url,omitempty"`
	Rating         float64 `json:"rating,omitempty"`
	PartOf         int     `json:"part_of,omitempty"`
	// Watched is the person's mark on the episode.
	Watched  bool      `json:"watched,omitempty"`
	Versions []Version `json:"versions"`
}

// Edition is one cut of a title, such as the Director's Cut, with its files.
type Edition struct {
	ID             int64  `json:"id"`
	EditionTypeID  string `json:"edition_type_id"`
	DisplayName    string `json:"display_name"`
	ShortLabel     string `json:"short_label"`
	RuntimeSeconds int    `json:"runtime_seconds,omitempty"`
	// FromCache marks an edition the CineVault Cache told us about. With no
	// versions it's a placeholder: an edition the library doesn't have.
	FromCache bool          `json:"from_cache,omitempty"`
	Cache     *EditionCache `json:"cache,omitempty"`
	Versions  []Version     `json:"versions"`
}

// EditionCache is what the CineVault Cache says about an edition.
type EditionCache struct {
	Status          string          `json:"status"` // published or withdrawn ("No longer verified")
	DisplayName     string          `json:"display_name,omitempty"`
	RuntimeMin      int             `json:"runtime_min,omitempty"`
	RuntimeSources  []string        `json:"runtime_sources,omitempty"`
	DifferenceShort string          `json:"difference_short,omitempty"`
	DifferenceFull  json.RawMessage `json:"difference_full,omitempty"` // [{change, text, sources}]
	Confidence      string          `json:"confidence,omitempty"`
	// Facts is how well each fact is backed (cache decision 24):
	// {"runtime": {"status": "confirmed", "sources": ["s2"]}}.
	Facts json.RawMessage `json:"facts,omitempty"`
}

// Version is one file of an edition, such as a 4K or 1080p copy.
type Version struct {
	ID              int64   `json:"id"`
	Path            string  `json:"path"`
	SizeBytes       int64   `json:"size_bytes"`
	Label           string  `json:"label,omitempty"`
	Container       string  `json:"container,omitempty"`
	VideoCodec      string  `json:"video_codec,omitempty"`
	Width           int     `json:"width,omitempty"`
	Height          int     `json:"height,omitempty"`
	HDR             string  `json:"hdr,omitempty"`
	AudioCodec      string  `json:"audio_codec,omitempty"`
	AudioChannels   int     `json:"audio_channels,omitempty"`
	DurationSeconds float64 `json:"duration_seconds,omitempty"`
	Bitrate         int64   `json:"bitrate,omitempty"`
	EditionLocked   bool    `json:"edition_locked"`
	Missing         bool    `json:"missing"`
	// Explicit: the file is marked explicit (true) or clean (false); nil
	// when it says neither. FileAge is the age rating inside the file
	// (a comic's ComicInfo.xml).
	Explicit *bool `json:"explicit,omitempty"`
	FileAge  *int  `json:"file_age,omitempty"`
	// LastEpisode is the last episode in a multi-episode file, 0 otherwise.
	LastEpisode int `json:"last_episode,omitempty"`
	// PageCount is a comic's number of pages.
	PageCount int `json:"page_count,omitempty"`
	// Chapters are the file's chapter marks (audiobooks).
	Chapters []Chapter `json:"chapters,omitempty"`
}

// Chapter is a chapter mark within a file.
type Chapter struct {
	Start float64 `json:"start"` // seconds
	End   float64 `json:"end"`
	Name  string  `json:"name"`
}

// TitleCredits are a music video's on-screen credits from the CineVault
// Cache: artist, "song", album (year), label and director.
type TitleCredits struct {
	Song       string `json:"song"`
	Artist     string `json:"artist"`
	Album      string `json:"album,omitempty"`
	Year       int    `json:"year,omitempty"`
	Label      string `json:"label,omitempty"`
	Director   string `json:"director,omitempty"`
	Confidence string `json:"confidence,omitempty"`
}

// CastMember is one actor and their role.
// CacheExtra is what a subscriber's CineVault Cache record carries beyond
// the title's own fields (cache decision 16): ratings, artwork, and details
// such as awards and network. It's shown only while subscribed.
type CacheExtra struct {
	Ratings        *cacheapi.Ratings `json:"ratings,omitempty"`
	Artwork        *cacheapi.Artwork `json:"artwork,omitempty"`
	Awards         string            `json:"awards,omitempty"`
	Network        string            `json:"network,omitempty"`
	Status         string            `json:"status,omitempty"`
	Writers        []string          `json:"writers,omitempty"`
	Creators       []string          `json:"creators,omitempty"`
	Studios        []string          `json:"studios,omitempty"`
	Countries      []string          `json:"countries,omitempty"`
	Languages      []string          `json:"languages,omitempty"`
	ContentRatings []cacheapi.Rating `json:"content_ratings,omitempty"`
	MinAge         *int              `json:"min_age,omitempty"`
	// Recordings are explicit and clean marks for the title's recordings.
	Recordings  []cacheapi.RecordingMark `json:"recordings,omitempty"`
	Label       string                   `json:"label,omitempty"`
	Pages       int                      `json:"pages,omitempty"`
	ISBNs       []string                 `json:"isbns,omitempty"`
	ExternalIDs map[string]string        `json:"external_ids,omitempty"`
}

// Empty reports whether there's nothing to show.
func (e CacheExtra) Empty() bool {
	b, _ := json.Marshal(e)
	return string(b) == "{}"
}

type CastMember struct {
	Name       string `json:"name"`
	Character  string `json:"character,omitempty"`
	ProfileURL string `json:"profile_url,omitempty"`
}

// TitleProgress is a title's saved progress with what's needed to show how far
// along it is: the file's length (videos, audio) or page count (comics). For
// a show, the episode the file belongs to.
type TitleProgress struct {
	Progress
	DurationSeconds float64 `json:"duration_seconds,omitempty"`
	PageCount       int     `json:"page_count,omitempty"`
	SeasonNumber    int     `json:"season_number,omitempty"`
	EpisodeNumber   int     `json:"episode_number,omitempty"`
	EpisodeName     string  `json:"episode_name,omitempty"`
	// OffContinue: the person removed the title from Continue; playing it
	// again brings it back.
	OffContinue bool `json:"off_continue,omitempty"`
}

// Progress is where playback of a title stopped.
type Progress struct {
	VersionID       int64     `json:"version_id"`
	PositionSeconds float64   `json:"position_seconds"`  // for books, the fraction read (0 to 1)
	Locator         string    `json:"locator,omitempty"` // for books, the exact spot (an EPUB CFI)
	UpdatedAt       time.Time `json:"updated_at"`
}

// LinkMultiEpisodeFiles marks episodes held in another episode's file
// (S01E01-E02): an episode with no file of its own gets PartOf set to the
// episode number whose file covers it.
func LinkMultiEpisodeFiles(seasons []Season) {
	for si := range seasons {
		eps := seasons[si].Episodes
		for i := range eps {
			for _, v := range eps[i].Versions {
				for j := range eps {
					n := eps[j].Number
					if n > eps[i].Number && n <= v.LastEpisode && len(eps[j].Versions) == 0 {
						eps[j].PartOf = eps[i].Number
					}
				}
			}
		}
	}
}

// AlbumEdition is one edition of an album with its tracks.
type AlbumEdition struct {
	EditionID int64   `json:"edition_id"`
	Tracks    []Track `json:"tracks"`
}

// Track is one song on an album, with its files in that edition.
type Track struct {
	ID     int64  `json:"id"`
	Disc   int    `json:"disc"`
	Number int    `json:"number"` // 0 when unknown
	Name   string `json:"name"`
	Artist string `json:"artist,omitempty"` // when it differs from the album artist
	// Comic issues: when it came out ("1988-03-01"), how exact (day, month
	// or year) and from where (file: its ComicInfo.xml; comicvine).
	ReleaseDate      string    `json:"release_date,omitempty"`
	ReleasePrecision string    `json:"release_precision,omitempty"`
	ReleaseFrom      string    `json:"release_from,omitempty"`
	Versions         []Version `json:"versions"`
}

// Editable fields: the names the edit API and locks use.
const (
	FieldName        = "name"
	FieldYear        = "year"
	FieldArtist      = "artist" // also a book's author
	FieldOverview    = "overview"
	FieldGenres      = "genres"
	FieldSeries      = "series"
	FieldSeriesIndex = "series_index"
	FieldNarrator    = "narrator"
	FieldPublisher   = "publisher"
	FieldPoster      = "poster"
	// Movies and shows; a sort title also applies to every kind.
	FieldSortName      = "sort_name"
	FieldOriginalTitle = "original_title"
	FieldTagline       = "tagline"
	FieldDirectors     = "directors"
	// FieldContentRating is the age rating for the server's region, set by
	// hand; it wins over TMDb's and the cache's.
	FieldContentRating = "content_rating"
	FieldBackdrop      = "backdrop"
)

// TitleEdit is a person's change to a title's details. Each field given is
// saved and locked, so lookups and cache records leave it alone.
type TitleEdit struct {
	Name        *string   `json:"name"`
	Year        *int      `json:"year"`
	Artist      *string   `json:"artist"`
	Overview    *string   `json:"overview"`
	Genres      *[]string `json:"genres"`
	Series      *string   `json:"series"`
	SeriesIndex *float64  `json:"series_index"`
	Narrator    *string   `json:"narrator"`
	Publisher   *string   `json:"publisher"`
	// SortName "" sorts by the name again.
	SortName      *string   `json:"sort_name"`
	OriginalTitle *string   `json:"original_title"`
	Tagline       *string   `json:"tagline"`
	Directors     *[]string `json:"directors"`
	// ContentRating sets the age rating for ContentRatingRegion ("" takes
	// it away). The region is the server's, set by the handler.
	ContentRating       *string `json:"content_rating"`
	ContentRatingRegion string  `json:"-"`
}

// TitleLocks is a title's lock state: the whole title, and the fields kept
// as edited by hand.
type TitleLocks struct {
	Locked bool     `json:"locked"`
	Fields []string `json:"fields"`
}

// Keep is what to keep when a library is deleted, for a library rebuilt over
// the same files. Nothing is kept by default.
type Keep struct {
	// Details: each title's match and details, with the person's edits
	// and locks, so it needn't be looked up again.
	Details bool `json:"details"`
	// Art: posters and backgrounds the person chose or uploaded.
	Art bool `json:"art"`
	// Progress: where playback or reading stopped.
	Progress bool `json:"progress"`
	// Overlays: the library's poster overlay layout, for the next new
	// library of its kind.
	Overlays bool `json:"overlays"`
}

// Any reports whether anything is kept.
func (k Keep) Any() bool { return k.Details || k.Art || k.Progress || k.Overlays }

// Deleted is what deleting a library did.
type Deleted struct {
	// Titles is how many titles went with it; Kept how many of them have
	// something waiting for their files.
	Titles int `json:"titles"`
	Kept   int `json:"kept"`
	// KeptOverlays: its overlay layout waits for a new library.
	KeptOverlays bool `json:"kept_overlays"`
}

// Kept is what deleted libraries left waiting.
type Kept struct {
	// Titles waiting for a scan to find their files again.
	Titles int `json:"titles"`
	// Overlays: layouts waiting for a new library of their kind.
	Overlays []KeptOverlay `json:"overlays"`
}

// KeptOverlay is a deleted library's overlay layout.
type KeptOverlay struct {
	LibraryName string `json:"library_name"`
	MediaType   string `json:"media_type"`
}

// LetterCount is how many of a library's titles start with a letter, for
// the A–Z picker. Letter is "A"–"Z", or "#" for anything else.
type LetterCount struct {
	Letter string `json:"letter"`
	Count  int    `json:"count"`
}

// Browse sorts.
const (
	SortTitle    = "title"
	SortAdded    = "added"
	SortReleased = "released"
	SortYear     = "year"
	SortRating   = "rating"
	SortRuntime  = "runtime"
	// SortRecorded: when home videos were recorded (personal videos and
	// adult clips).
	SortRecorded = "recorded"
)

// BrowseSorts are the sorts a library can be browsed by.
var BrowseSorts = []string{SortTitle, SortAdded, SortReleased, SortYear, SortRating, SortRuntime, SortRecorded}

// BrowseQuery is one page of a library: its order and filters. Region and
// Subscribed decide which age rating a title has: the cache's for a
// subscriber, else TMDb's, for the region.
type BrowseQuery struct {
	ByArtist   bool
	From       string // a letter, title sort only
	Offset     int
	Limit      int
	Sort       string
	Desc       bool
	Genres     []string // any of them
	Ratings    []string // age ratings in Region; any of them ("none": not rated)
	Artist     string   // an artist or author, any case; "" any
	Series     string   // a series, any case; "" any
	YearFrom   int      // 0: no bound
	YearTo     int
	Region     string
	Subscribed bool
	// Access hides what the viewer may not see (phase 2 of accounts).
	Access TitleFilter
}

// Facets are what a library's titles can be filtered by, with how many
// titles have each.
type Facets struct {
	Genres  []FacetCount `json:"genres"`
	Ratings []FacetCount `json:"ratings"`
	YearMin int          `json:"year_min,omitempty"`
	YearMax int          `json:"year_max,omitempty"`
}

// FacetCount is one filter value and its number of titles.
type FacetCount struct {
	Value string `json:"value"`
	Count int    `json:"count"`
}

// GroupedByArtist reports whether a library of this media type lists its
// titles under each artist or author, and so sorts and pages by them.
func GroupedByArtist(mediaType string) bool {
	switch mediaType {
	case "musicvideo", "music", "audiobook", "book":
		return true
	}
	return false
}
