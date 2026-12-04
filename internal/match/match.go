// Package match links library titles to TMDb and stores their metadata.
package match

import (
	"context"
	"errors"
	"fmt"
	"github.com/JustinTDCT/CineVault/pkg/titlematch"
	"strconv"

	"github.com/JustinTDCT/CineVault/internal/progress"
	"github.com/JustinTDCT/CineVault/internal/tmdb"
)

// Title is a title waiting to be matched.
type Title struct {
	ID        int64
	MediaType string // "movie" or "tv"
	Name      string // as read from file names
	Year      int    // 0 when unknown
	TMDbID    int    // from a {tmdb-…} tag, 0 when absent
	// IMDbID and TVDBID come from names or hint files; the matcher turns them
	// into a TMDb ID.
	IMDbID string
	TVDBID int
	// Adult: in an adult movie library, so searches include TMDb's adult
	// titles.
	Adult bool
}

// AdultSearcher searches TMDb's movies with its adult titles included;
// tmdb.Client is one. A Source that isn't searches without them.
type AdultSearcher interface {
	SearchAdultMovie(ctx context.Context, query string, year int) ([]tmdb.SearchResult, error)
}

// searchMovie searches for a film, with adult titles for an adult library.
func searchMovie(ctx context.Context, src interface {
	SearchMovie(ctx context.Context, query string, year int) ([]tmdb.SearchResult, error)
}, adult bool, query string, year int) ([]tmdb.SearchResult, error) {
	if a, ok := src.(AdultSearcher); ok && adult {
		return a.SearchAdultMovie(ctx, query, year)
	}
	return src.SearchMovie(ctx, query, year)
}

// Store is what the matcher needs from the database.
type Store interface {
	// TitlesToMatch returns titles that are unmatched or failed with an error.
	TitlesToMatch(ctx context.Context, libraryID int64) ([]Title, error)
	SaveMatch(ctx context.Context, titleID int64, m tmdb.Movie) error
	// SaveSeason stores a season's details and all its episodes, owned or not.
	SaveSeason(ctx context.Context, titleID int64, s tmdb.Season) error
	// ShowsNeedingEpisodes lists matched shows with episodes that have no TMDb
	// details yet (new files since the show was matched), by season.
	ShowsNeedingEpisodes(ctx context.Context, libraryID int64) ([]ShowSeasons, error)
	// TitlesNeedingCredits lists matched movies and shows with no cast yet
	// (matched before cast was stored).
	TitlesNeedingCredits(ctx context.Context, libraryID int64) ([]Title, error)
	// SaveCredits stores a title's cast and directors (a show's creators).
	SaveCredits(ctx context.Context, titleID int64, c tmdb.Credits) error
	// TitlesNeedingRatings lists matched movies and shows whose age ratings
	// haven't been fetched (matched before they were stored).
	TitlesNeedingRatings(ctx context.Context, libraryID int64) ([]Title, error)
	// SaveAgeRatings stores a title's age ratings by country.
	SaveAgeRatings(ctx context.Context, titleID int64, r []tmdb.AgeRating) error
	// SaveMatchFailure records status "not_found" or "error".
	SaveMatchFailure(ctx context.Context, titleID int64, status, message string) error
}

// Source is the TMDb API (tmdb.Client in production).
type Source interface {
	SearchMovie(ctx context.Context, query string, year int) ([]tmdb.SearchResult, error)
	Movie(ctx context.Context, id int) (tmdb.Movie, error)
	SearchTV(ctx context.Context, query string, year int) ([]tmdb.SearchResult, error)
	TV(ctx context.Context, id int) (tmdb.Show, error)
	Season(ctx context.Context, showID, season int) (tmdb.Season, error)
	// Find turns an IMDb or TVDB ID into TMDb's.
	Find(ctx context.Context, id, source string) (tmdb.Found, error)
}

// ShowSeasons is a matched show and the seasons to fetch for it.
type ShowSeasons struct {
	TitleID int64
	Name    string
	TMDbID  int
	Seasons []int
	// Order is the show's episode order ("" for TMDb's aired order) and
	// TVDBID its TVDB series, for TVDB orders.
	Order  string
	TVDBID int
}

// Result summarizes a matching run.
type Result struct {
	Matched  int `json:"matched"`
	NotFound int `json:"not_found"`
	Errors   int `json:"errors"`
	// Review is how many came close but need a person to confirm.
	Review int `json:"review"`
	// Episodes is how many TV episodes had details fetched.
	Episodes int `json:"episodes"`
	// Credits is how many titles matched earlier had their cast fetched.
	Credits  int      `json:"credits"`
	Messages []string `json:"messages"`
}

// Matcher matches titles in movie and TV libraries.
type Matcher struct {
	Store  Store
	Source Source
	// Orders fetches shows' episodes in another order than TMDb's aired
	// one; nil leaves such shows' new episodes without details.
	Orders *Orders
}

// MatchLibrary matches every unmatched title in the library. A rejected TMDb
// token stops the run, since every other title would fail the same way.
func (m Matcher) MatchLibrary(ctx context.Context, libraryID int64) (Result, error) {
	res := Result{Messages: []string{}}
	titles, err := m.Store.TitlesToMatch(ctx, libraryID)
	if err != nil {
		return res, fmt.Errorf("load titles to match: %w", err)
	}
	for i, t := range titles {
		if err := ctx.Err(); err != nil {
			return res, err
		}
		progress.Report(ctx, "Matching on TMDb", i, len(titles))
		if t.TMDbID == 0 {
			id, err := m.fromOtherID(ctx, t)
			if errors.Is(err, tmdb.ErrUnauthorized) {
				return res, err
			}
			t.TMDbID = id // a failed lookup falls back to searching
		}
		var (
			movie tmdb.Movie
			show  tmdb.Show
			found bool
			err   error
		)
		if t.MediaType == "tv" {
			show, found, err = m.findShow(ctx, t)
			movie = show.AsMovie()
		} else {
			movie, found, err = m.find(ctx, t)
		}
		var review *ReviewError
		switch {
		case errors.Is(err, tmdb.ErrUnauthorized):
			return res, err
		case errors.As(err, &review):
			res.Review++
			res.Messages = append(res.Messages, label(t)+": "+review.Error())
			if serr := m.Store.SaveMatchFailure(ctx, t.ID, "review", review.Error()); serr != nil {
				return res, serr
			}
		case err != nil:
			res.Errors++
			res.Messages = append(res.Messages, fmt.Sprintf("%s: %v", label(t), err))
			if serr := m.Store.SaveMatchFailure(ctx, t.ID, "error", err.Error()); serr != nil {
				return res, serr
			}
		case !found:
			res.NotFound++
			res.Messages = append(res.Messages, label(t)+": no match on TMDb")
			if serr := m.Store.SaveMatchFailure(ctx, t.ID, "not_found", "no match on TMDb"); serr != nil {
				return res, serr
			}
		default:
			if err := m.Store.SaveMatch(ctx, t.ID, movie); err != nil {
				return res, fmt.Errorf("save match for %s: %w", label(t), err)
			}
			res.Matched++
			if t.MediaType == "tv" {
				var seasons []int
				for _, s := range show.Seasons {
					seasons = append(seasons, s.SeasonNumber)
				}
				if err := m.fetchSeasons(ctx, ShowSeasons{TitleID: t.ID, Name: label(t), TMDbID: show.ID, Seasons: seasons}, &res); err != nil {
					return res, err
				}
			}
		}
	}

	// Cast for titles matched before cast was stored.
	if err := m.fetchCredits(ctx, libraryID, &res); err != nil {
		return res, err
	}
	// Age ratings for titles matched before they were stored.
	if err := m.fetchRatings(ctx, libraryID, &res); err != nil {
		return res, err
	}

	// Episodes added to shows that were matched on an earlier scan.
	shows, err := m.Store.ShowsNeedingEpisodes(ctx, libraryID)
	if err != nil {
		return res, fmt.Errorf("load shows with new episodes: %w", err)
	}
	for i, s := range shows {
		progress.Report(ctx, "Getting new episodes from TMDb", i, len(shows))
		if err := m.fetchSeasons(ctx, s, &res); err != nil {
			return res, err
		}
	}
	return res, nil
}

// fetchCredits stores the cast of matched titles that have none yet. A
// failure is reported and the title is tried again on the next match.
func (m Matcher) fetchCredits(ctx context.Context, libraryID int64, res *Result) error {
	titles, err := m.Store.TitlesNeedingCredits(ctx, libraryID)
	if err != nil {
		return fmt.Errorf("load titles needing cast: %w", err)
	}
	for i, t := range titles {
		progress.Report(ctx, "Getting cast from TMDb", i, len(titles))
		if err := ctx.Err(); err != nil {
			return err
		}
		var credits tmdb.Credits
		if t.MediaType == "tv" {
			var s tmdb.Show
			s, err = m.Source.TV(ctx, t.TMDbID)
			credits = s.AsMovie().Credits
		} else {
			var mv tmdb.Movie
			mv, err = m.Source.Movie(ctx, t.TMDbID)
			credits = mv.Credits
		}
		if errors.Is(err, tmdb.ErrUnauthorized) {
			return err
		}
		if err != nil {
			res.Messages = append(res.Messages, fmt.Sprintf("%s: cast: %v", label(t), err))
			continue
		}
		if err := m.Store.SaveCredits(ctx, t.ID, credits); err != nil {
			return fmt.Errorf("save cast for %s: %w", label(t), err)
		}
		res.Credits++
	}
	return nil
}

// fetchRatings stores the age ratings of matched titles that have none yet.
// A failure is reported and the title is tried again on the next match.
func (m Matcher) fetchRatings(ctx context.Context, libraryID int64, res *Result) error {
	titles, err := m.Store.TitlesNeedingRatings(ctx, libraryID)
	if err != nil {
		return fmt.Errorf("load titles needing age ratings: %w", err)
	}
	for i, t := range titles {
		progress.Report(ctx, "Getting age ratings from TMDb", i, len(titles))
		if err := ctx.Err(); err != nil {
			return err
		}
		var mv tmdb.Movie
		if t.MediaType == "tv" {
			var s tmdb.Show
			s, err = m.Source.TV(ctx, t.TMDbID)
			mv = s.AsMovie()
		} else {
			mv, err = m.Source.Movie(ctx, t.TMDbID)
		}
		if errors.Is(err, tmdb.ErrUnauthorized) {
			return err
		}
		if err != nil {
			res.Messages = append(res.Messages, fmt.Sprintf("%s: age ratings: %v", label(t), err))
			continue
		}
		if err := m.Store.SaveAgeRatings(ctx, t.ID, mv.AgeRatings()); err != nil {
			return fmt.Errorf("save age ratings for %s: %w", label(t), err)
		}
	}
	return nil
}

// fetchSeasons stores each season's episodes. A season TMDb doesn't have is
// skipped; other failures are reported and the rest carry on.
func (m Matcher) fetchSeasons(ctx context.Context, s ShowSeasons, res *Result) error {
	if s.Order != "" && s.Order != OrderTMDb {
		// Another order: all its seasons come in one go.
		if m.Orders == nil {
			return nil
		}
		seasons, err := m.Orders.Seasons(ctx, ShowOrder{TitleID: s.TitleID, TMDbID: s.TMDbID, TVDBID: s.TVDBID}, s.Order)
		if err != nil {
			res.Errors++
			res.Messages = append(res.Messages, fmt.Sprintf("%s episodes: %v", s.Name, err))
			return nil
		}
		for _, season := range seasons {
			if err := m.Store.SaveSeason(ctx, s.TitleID, season); err != nil {
				return fmt.Errorf("save %s season %d: %w", s.Name, season.SeasonNumber, err)
			}
			res.Episodes += len(season.Episodes)
		}
		return nil
	}
	for _, n := range s.Seasons {
		season, err := m.Source.Season(ctx, s.TMDbID, n)
		switch {
		case errors.Is(err, tmdb.ErrNotFound):
			continue
		case errors.Is(err, tmdb.ErrUnauthorized):
			return err
		case err != nil:
			res.Errors++
			res.Messages = append(res.Messages, fmt.Sprintf("%s season %d: %v", s.Name, n, err))
			continue
		}
		if err := m.Store.SaveSeason(ctx, s.TitleID, season); err != nil {
			return fmt.Errorf("save %s season %d: %w", s.Name, n, err)
		}
		res.Episodes += len(season.Episodes)
	}
	return nil
}

func (m Matcher) findShow(ctx context.Context, t Title) (tmdb.Show, bool, error) {
	if t.TMDbID > 0 {
		show, err := m.Source.TV(ctx, t.TMDbID)
		if errors.Is(err, tmdb.ErrNotFound) {
			return show, false, nil
		}
		return show, err == nil, err
	}
	results, err := m.Source.SearchTV(ctx, t.Name, t.Year)
	if err != nil {
		return tmdb.Show{}, false, err
	}
	best, ok := Pick(t, results)
	if !ok && t.Year > 0 {
		more, err := m.Source.SearchTV(ctx, t.Name, 0)
		if err != nil {
			return tmdb.Show{}, false, err
		}
		best, ok = Pick(t, more)
		results = append(results, more...)
	}
	if !ok {
		return tmdb.Show{}, false, closestTMDb(t, results)
	}
	show, err := m.Source.TV(ctx, best.ID)
	return show, err == nil, err
}

func (m Matcher) find(ctx context.Context, t Title) (tmdb.Movie, bool, error) {
	if t.TMDbID > 0 {
		movie, err := m.Source.Movie(ctx, t.TMDbID)
		if errors.Is(err, tmdb.ErrNotFound) {
			return movie, false, nil
		}
		return movie, err == nil, err
	}
	results, err := searchMovie(ctx, m.Source, t.Adult, t.Name, t.Year)
	if err != nil {
		return tmdb.Movie{}, false, err
	}
	best, ok := Pick(t, results)
	if !ok && t.Year > 0 {
		// Release years differ between countries; retry without the year.
		more, err := searchMovie(ctx, m.Source, t.Adult, t.Name, 0)
		if err != nil {
			return tmdb.Movie{}, false, err
		}
		best, ok = Pick(t, more)
		results = append(results, more...)
	}
	if !ok {
		return tmdb.Movie{}, false, closestTMDb(t, results)
	}
	movie, err := m.Source.Movie(ctx, best.ID)
	return movie, err == nil, err
}

// Pick chooses the search result that matches the title, or reports none.
// The name must match TMDb's title or original title once punctuation,
// case and a leading "The" are ignored. When the file has a year, the
// release year must be within one year of it (release dates vary by country).
// Among acceptable results, an exact year wins, then TMDb's own ranking.
func Pick(t Title, results []tmdb.SearchResult) (tmdb.SearchResult, bool) {
	want := Normalize(t.Name)
	bestScore := -1
	var best tmdb.SearchResult
	for _, r := range results {
		if Normalize(r.Title) != want && Normalize(r.OriginalTitle) != want {
			continue
		}
		score := 0
		if t.Year > 0 {
			switch d := r.Year() - t.Year; {
			case d == 0:
				score = 2
			case d == 1 || d == -1:
				score = 1
			default:
				continue
			}
		}
		if score > bestScore {
			best, bestScore = r, score
		}
	}
	return best, bestScore >= 0
}

// Normalize makes titles comparable (titlematch.Normalize): lowercase,
// "&" as "and", punctuation removed, and a leading "the" dropped.
func Normalize(s string) string { return titlematch.Normalize(s) }

func label(t Title) string {
	if t.Year > 0 {
		return fmt.Sprintf("%s (%d)", t.Name, t.Year)
	}
	return t.Name
}

func foldAccents(s string) string { return titlematch.FoldAccents(s) }

// closestTMDb offers the nearest search result for review when none matched
// outright: a similar title, or the same title years apart.
func closestTMDb(t Title, results []tmdb.SearchResult) error {
	return closest(results,
		func(r tmdb.SearchResult) bool { return r.ID > 0 },
		func(r tmdb.SearchResult) float64 {
			return max(Similarity(r.Title, t.Name), Similarity(r.OriginalTitle, t.Name)) - yearPenalty(t.Year, r.Year())
		},
		func(r tmdb.SearchResult) string { return withYear(r.Title, r.Year()) })
}

// fromOtherID turns an IMDb or TVDB ID from names or hint files into a TMDb
// ID of the title's kind; 0 when TMDb doesn't know it.
func (m Matcher) fromOtherID(ctx context.Context, t Title) (int, error) {
	try := func(id, source string) (int, error) {
		f, err := m.Source.Find(ctx, id, source)
		if err != nil {
			return 0, err
		}
		if t.MediaType == "tv" {
			return f.TVID, nil
		}
		return f.MovieID, nil
	}
	if t.IMDbID != "" {
		if id, err := try(t.IMDbID, "imdb_id"); err != nil || id > 0 {
			return id, err
		}
	}
	if t.TVDBID > 0 && t.MediaType == "tv" {
		return try(strconv.Itoa(t.TVDBID), "tvdb_id")
	}
	return 0, nil
}
