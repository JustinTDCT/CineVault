package match

import (
	"context"
	"errors"
	"strconv"
	"strings"

	"github.com/JustinTDCT/CineVault/internal/musicbrainz"
	"github.com/JustinTDCT/CineVault/internal/tmdb"
)

// Fixing one title's match by hand, as Plex's Fix Match does: search the
// title's source with a name (and artist or author) and year a person can
// change, pick a result, and the title is matched to it. "Match again" runs
// the automatic match for the one title.

// Candidate is a search result a person can match a title to.
type Candidate struct {
	ID        string `json:"id"` // the source's ID: "679", "OL45883W", a MusicBrainz UUID
	Title     string `json:"title"`
	Subtitle  string `json:"subtitle,omitempty"` // artist, author, album, publisher or kind
	Year      int    `json:"year,omitempty"`
	Overview  string `json:"overview,omitempty"`
	PosterURL string `json:"poster_url,omitempty"`
	// Current marks the title's present match.
	Current bool `json:"current,omitempty"`
}

// FixTitle is a title as Fix Match sees it.
type FixTitle struct {
	ID        int64
	LibraryID int64
	MediaType string
	// Kind is its library's kind (catalog.Kinds): adult movies search
	// TMDb's adult titles too; personal videos and adult clips aren't
	// looked up at all.
	Kind   string
	Name   string // as shown, a person's edit included
	Artist string // artist or author as shown, else from the files
	Year   int
	// MatchID is the source ID it's matched to now, "" when unmatched.
	MatchID string
	// Locked: the whole title is locked, so nothing may change it.
	Locked bool
	// A show's episode order and TVDB series, kept by Refresh.
	EpisodeOrder string
	TVDBID       int
}

// FixStore is what fixing a match needs from the database.
type FixStore interface {
	// FixTitle returns one title, or an error wrapping ErrNoTitle.
	FixTitle(ctx context.Context, id int64) (FixTitle, error)
	SaveMatch(ctx context.Context, titleID int64, m tmdb.Movie) error
	SaveSeason(ctx context.Context, titleID int64, s tmdb.Season) error
	SaveMusicVideoMatch(ctx context.Context, titleID int64, m MusicVideoMatch) error
	SaveLookup(ctx context.Context, titleID int64, f Found) error
}

var (
	// ErrNoTitle: there's no title with that ID.
	ErrNoTitle = errors.New("no such title")
	// ErrNoSource: the title's library isn't matched to an outside source,
	// or the source isn't set up (no TMDb token, no Comic Vine key).
	ErrNoSource = errors.New("this title isn't matched to an outside source here")
	// ErrLocked: the whole title is locked.
	ErrLocked = errors.New("this title is locked; unlock it to change its match")
	// ErrGone: the chosen result isn't in the source's answer any more.
	ErrGone = errors.New("that result is no longer in the search results; search again")
)

// Fixer searches and fixes single titles' matches. A source left nil is
// one that isn't set up.
type Fixer struct {
	Store       FixStore
	TMDb        Source           // movies and shows
	MusicVideos MusicVideoSource // MusicBrainz recordings
	Finders     map[string]Finder
	Orders      *Orders // a show's chosen episode order, kept by Refresh
}

// Source names where a title of this media type is matched, "" for none.
func (f Fixer) Source(mediaType string) string {
	switch mediaType {
	case "movie", "tv":
		if f.TMDb != nil {
			return "TMDb"
		}
	case "musicvideo":
		if f.MusicVideos != nil {
			return "MusicBrainz"
		}
	default:
		if fd, ok := f.Finders[mediaType]; ok && fd != nil {
			return fd.Source()
		}
	}
	return ""
}

// Title loads a title.
func (f Fixer) Title(ctx context.Context, id int64) (FixTitle, error) {
	return f.Store.FixTitle(ctx, id)
}

// Search lists what the title's source has for name, artist and year (a
// year of 0 searches every year), best first, with the present match marked.
func (f Fixer) Search(ctx context.Context, t FixTitle, name, artist string, year int) ([]Candidate, error) {
	if f.Source(t.MediaType) == "" {
		return nil, ErrNoSource
	}
	name, artist = strings.TrimSpace(name), strings.TrimSpace(artist)
	if name == "" {
		return []Candidate{}, nil
	}
	var out []Candidate
	var err error
	switch t.MediaType {
	case "movie", "tv":
		out, err = f.searchTMDb(ctx, t.MediaType, t.Kind == "adult_movie", name, year)
	case "musicvideo":
		var recs []candidateRecording
		recs, err = f.searchRecordings(ctx, name, artist)
		for _, r := range recs {
			out = append(out, r.Candidate)
		}
	default:
		out, err = f.Finders[t.MediaType].Search(ctx, LookupItem{ID: t.ID, MediaType: t.MediaType, Name: name, Artist: artist, Year: year})
		if err == nil && year > 0 {
			out = preferYear(out, year)
		}
	}
	if err != nil {
		return nil, err
	}
	if out == nil {
		out = []Candidate{}
	}
	for i := range out {
		// Results from several sources carry the source's place ("2:abc").
		_, id, cut := strings.Cut(out[i].ID, ":")
		out[i].Current = t.MatchID != "" && (out[i].ID == t.MatchID || (cut && id == t.MatchID))
	}
	return out, nil
}

// Apply matches the title to the result with this ID from the same search.
// Fields a person locked keep their values.
func (f Fixer) Apply(ctx context.Context, t FixTitle, name, artist string, year int, id string) error {
	if f.Source(t.MediaType) == "" {
		return ErrNoSource
	}
	if t.Locked {
		return ErrLocked
	}
	switch t.MediaType {
	case "movie", "tv":
		n, err := strconv.Atoi(id)
		if err != nil || n <= 0 {
			return ErrGone
		}
		return f.applyTMDb(ctx, t, n)
	case "musicvideo":
		recs, err := f.searchRecordings(ctx, name, artist)
		if err != nil {
			return err
		}
		for _, r := range recs {
			if r.ID == id {
				return f.Store.SaveMusicVideoMatch(ctx, t.ID, recordingMatch(r.rec))
			}
		}
		return ErrGone
	default:
		found, ok, err := f.Finders[t.MediaType].Get(ctx, LookupItem{ID: t.ID, MediaType: t.MediaType, Name: name, Artist: artist, Year: year}, id)
		if err != nil {
			return err
		}
		if !ok {
			return ErrGone
		}
		return f.Store.SaveLookup(ctx, t.ID, found)
	}
}

// Refresh runs the automatic match for one title, by the name, artist and
// year it shows. When nothing matches, the title keeps the match it has.
func (f Fixer) Refresh(ctx context.Context, t FixTitle) (Result, error) {
	res := Result{Messages: []string{}}
	src := f.Source(t.MediaType)
	if src == "" {
		return res, ErrNoSource
	}
	if t.Locked {
		return res, ErrLocked
	}
	label := t.Name
	if t.Artist != "" {
		label = t.Artist + " – " + t.Name
	}
	notFound := func(why string) (Result, error) {
		res.NotFound++
		res.Messages = append(res.Messages, label+": "+why)
		return res, nil
	}
	switch t.MediaType {
	case "movie", "tv":
		m := Matcher{Store: nilMatchStore{f.Store}, Source: f.TMDb}
		ti := Title{ID: t.ID, MediaType: t.MediaType, Name: t.Name, Year: t.Year}
		var id int
		if t.MediaType == "tv" {
			show, ok, err := m.findShow(ctx, ti)
			if err != nil {
				return res, err
			}
			if !ok {
				return notFound("no match on TMDb")
			}
			id = show.ID
		} else {
			movie, ok, err := m.find(ctx, ti)
			if err != nil {
				return res, err
			}
			if !ok {
				return notFound("no match on TMDb")
			}
			id = movie.ID
		}
		if err := f.applyTMDb(ctx, t, id); err != nil {
			return res, err
		}
	case "musicvideo":
		if Normalize(t.Artist) == "" {
			return notFound(`no artist; name the file "Artist - Song" or edit the artist`)
		}
		recs, err := f.MusicVideos.SearchRecordings(ctx, t.Artist, t.Name)
		if err != nil {
			return res, err
		}
		rec, ok := PickRecording(MusicVideo{ID: t.ID, Artist: t.Artist, Song: t.Name}, recs)
		if !ok {
			return notFound("no match on MusicBrainz")
		}
		if err := f.Store.SaveMusicVideoMatch(ctx, t.ID, recordingMatch(rec)); err != nil {
			return res, err
		}
	default:
		fd := f.Finders[t.MediaType]
		if fd.NeedsArtist() && Normalize(t.Artist) == "" {
			return notFound("no artist or author; edit the title to add one")
		}
		found, ok, err := fd.Find(ctx, LookupItem{ID: t.ID, MediaType: t.MediaType, Name: t.Name, Artist: t.Artist, Year: t.Year})
		if err != nil {
			return res, err
		}
		if !ok {
			return notFound("no match on " + src)
		}
		if err := f.Store.SaveLookup(ctx, t.ID, found); err != nil {
			return res, err
		}
	}
	res.Matched++
	return res, nil
}

func (f Fixer) searchTMDb(ctx context.Context, mediaType string, adult bool, name string, year int) ([]Candidate, error) {
	search := func(ctx context.Context, q string, y int) ([]tmdb.SearchResult, error) {
		return searchMovie(ctx, f.TMDb, adult, q, y)
	}
	if mediaType == "tv" {
		search = f.TMDb.SearchTV
	}
	results, err := search(ctx, name, year)
	if err == nil && len(results) == 0 && year > 0 {
		// Release years differ between countries; widen to every year.
		results, err = search(ctx, name, 0)
	}
	if err != nil {
		return nil, err
	}
	out := make([]Candidate, 0, len(results))
	for _, r := range results {
		c := Candidate{ID: strconv.Itoa(r.ID), Title: r.Title, Year: r.Year(), Overview: r.Overview}
		if r.OriginalTitle != "" && r.OriginalTitle != r.Title {
			c.Subtitle = r.OriginalTitle
		}
		if r.PosterPath != "" {
			c.PosterURL = tmdb.ImageBaseURL + "w185" + r.PosterPath
		}
		out = append(out, c)
	}
	return out, nil
}

// applyTMDb matches a movie or show to a TMDb ID, with a show's seasons.
func (f Fixer) applyTMDb(ctx context.Context, t FixTitle, id int) error {
	if t.MediaType == "tv" {
		show, err := f.TMDb.TV(ctx, id)
		if errors.Is(err, tmdb.ErrNotFound) {
			return ErrGone
		}
		if err != nil {
			return err
		}
		if err := f.Store.SaveMatch(ctx, t.ID, show.AsMovie()); err != nil {
			return err
		}
		var seasons []int
		for _, s := range show.Seasons {
			seasons = append(seasons, s.SeasonNumber)
		}
		m := Matcher{Store: nilMatchStore{f.Store}, Source: f.TMDb, Orders: f.Orders}
		var res Result
		order := t.EpisodeOrder
		if strconv.Itoa(id) != t.MatchID {
			order = "" // another show: its orders differ (SaveMatch cleared it)
		}
		return m.fetchSeasons(ctx, ShowSeasons{TitleID: t.ID, Name: t.Name, TMDbID: show.ID, Seasons: seasons,
			Order: order, TVDBID: t.TVDBID}, &res)
	}
	movie, err := f.TMDb.Movie(ctx, id)
	if errors.Is(err, tmdb.ErrNotFound) {
		return ErrGone
	}
	if err != nil {
		return err
	}
	return f.Store.SaveMatch(ctx, t.ID, movie)
}

// candidateRecording is a recording as a candidate, with the recording
// itself for Apply.
type candidateRecording struct {
	Candidate
	rec musicbrainz.Recording
}

func (f Fixer) searchRecordings(ctx context.Context, song, artist string) ([]candidateRecording, error) {
	recs, err := f.MusicVideos.SearchRecordings(ctx, artist, song)
	if err != nil {
		return nil, err
	}
	out := make([]candidateRecording, 0, len(recs))
	for _, r := range recs {
		if r.ID == "" {
			continue
		}
		mm := recordingMatch(r)
		out = append(out, candidateRecording{
			Candidate: Candidate{ID: r.ID, Title: r.Title, Subtitle: joinNonEmpty(" · ", r.Artist, mm.Album), Year: mm.Year},
			rec:       r,
		})
	}
	return out, nil
}

// preferYear puts results from the year first, keeping the source's order
// otherwise.
func preferYear(cs []Candidate, year int) []Candidate {
	out := make([]Candidate, 0, len(cs))
	for _, c := range cs {
		if c.Year == year {
			out = append(out, c)
		}
	}
	for _, c := range cs {
		if c.Year != year {
			out = append(out, c)
		}
	}
	return out
}

func joinNonEmpty(sep string, parts ...string) string {
	var keep []string
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			keep = append(keep, p)
		}
	}
	return strings.Join(keep, sep)
}

// nilMatchStore lets Matcher's helpers save seasons through a FixStore; the
// library-wide methods they don't call are left out.
type nilMatchStore struct{ FixStore }

func (nilMatchStore) TitlesToMatch(context.Context, int64) ([]Title, error) { return nil, nil }
func (nilMatchStore) ShowsNeedingEpisodes(context.Context, int64) ([]ShowSeasons, error) {
	return nil, nil
}
func (nilMatchStore) TitlesNeedingCredits(context.Context, int64) ([]Title, error)  { return nil, nil }
func (nilMatchStore) TitlesNeedingRatings(context.Context, int64) ([]Title, error)  { return nil, nil }
func (nilMatchStore) SaveAgeRatings(context.Context, int64, []tmdb.AgeRating) error { return nil }
func (nilMatchStore) SaveCredits(context.Context, int64, tmdb.Credits) error        { return nil }
func (nilMatchStore) SaveMatchFailure(context.Context, int64, string, string) error {
	return nil
}
