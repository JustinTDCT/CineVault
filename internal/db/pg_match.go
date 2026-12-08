package db

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/JustinTDCT/CineVault/internal/match"
	"github.com/JustinTDCT/CineVault/internal/scan"
	"github.com/JustinTDCT/CineVault/internal/tmdb"
)

// The DB is the matcher's store, and Fix Match's.
var (
	_ match.Store    = (*DB)(nil)
	_ match.FixStore = (*DB)(nil)
)

// TitlesToMatch implements match.Store.
func (d *DB) TitlesToMatch(ctx context.Context, libraryID int64) ([]match.Title, error) {
	rows, err := d.Pool.Query(ctx, sqlTitlesToMatch, libraryID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []match.Title{}
	for rows.Next() {
		var t match.Title
		if err := rows.Scan(&t.ID, &t.MediaType, &t.Name, &t.Year, &t.TMDbID, &t.IMDbID, &t.TVDBID, &t.Adult); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// SaveMatch implements match.Store.
func (d *DB) SaveMatch(ctx context.Context, titleID int64, m tmdb.Movie) error {
	collectionID, collectionName := 0, ""
	if m.Collection != nil {
		collectionID, collectionName = m.Collection.ID, m.Collection.Name
	}
	tx, err := d.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	// Matched to another TMDb ID before (Fix Match): what the cache said
	// about the old one's editions doesn't apply, and editions it added that
	// have no files go.
	var rekeyed bool
	if err := tx.QueryRow(ctx, `SELECT tmdb_id IS NOT NULL AND tmdb_id IS DISTINCT FROM $2 FROM titles WHERE id = $1`, titleID, m.ID).Scan(&rekeyed); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, sqlSaveMatch,
		titleID, m.ID, m.IMDbID, m.Title, scan.SortName(m.Title), m.OriginalTitle,
		m.Overview, m.Tagline, m.ReleaseDate, m.Year(), m.Runtime,
		m.PosterPath, m.BackdropPath, m.GenreNames(), m.VoteAverage,
		collectionID, collectionName, castJSON(m.Credits), m.Credits.Directors(), ratingsJSON(m.AgeRatings())); err != nil {
		return err
	}
	if rekeyed {
		if _, err := tx.Exec(ctx, `
			DELETE FROM editions e WHERE e.title_id = $1 AND e.from_cache
			  AND NOT EXISTS (SELECT 1 FROM versions v WHERE v.edition_id = e.id)`, titleID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE editions SET cache_display_name = NULL, cache_runtime_min = NULL, cache_runtime_sources = NULL,
			       cache_difference_short = NULL, cache_difference_full = NULL, cache_confidence = NULL, cache_status = NULL, cache_facts = NULL,
			       from_cache = false
			WHERE title_id = $1`, titleID); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

// FixTitle implements match.FixStore: a title by ID, by the name, artist and
// year it shows, with the source ID it's matched to now.
func (d *DB) FixTitle(ctx context.Context, id int64) (match.FixTitle, error) {
	var t match.FixTitle
	err := d.Pool.QueryRow(ctx, `
		SELECT id, library_id, media_type, (SELECT kind FROM libraries l WHERE l.id = titles.library_id),
		       name, COALESCE(NULLIF(artist, ''), file_artist, ''), COALESCE(year, file_year, 0),
		       COALESCE(CASE media_type
		         WHEN 'musicvideo' THEN mb_recording_id
		         WHEN 'music' THEN mb_release_group_id
		         WHEN 'book' THEN COALESCE(ol_work_id, google_books_id)
		         WHEN 'audiobook' THEN CASE WHEN match_source = 'Audible' THEN asin ELSE COALESCE(ol_work_id, google_books_id) END
		         WHEN 'comic' THEN comicvine_id::text
		         ELSE tmdb_id::text END, ''),
		       '*' = ANY(locked_fields), COALESCE(episode_order, ''), COALESCE(tvdb_id, 0)
		FROM titles WHERE id = $1`, id).Scan(&t.ID, &t.LibraryID, &t.MediaType, &t.Kind, &t.Name, &t.Artist, &t.Year, &t.MatchID, &t.Locked,
		&t.EpisodeOrder, &t.TVDBID)
	if errors.Is(err, pgx.ErrNoRows) {
		return t, fmt.Errorf("title %d: %w", id, match.ErrNoTitle)
	}
	return t, err
}

// storedCast is a cast member as kept in titles.cast_members.
type storedCast struct {
	Name        string `json:"name"`
	Character   string `json:"character,omitempty"`
	ProfilePath string `json:"profile_path,omitempty"`
}

// castJSON is the top of the bill as stored; "[]" when TMDb lists no one.
func castJSON(c tmdb.Credits) []byte {
	out := []storedCast{}
	for _, m := range c.TopCast() {
		out = append(out, storedCast{Name: m.Name, Character: m.Character, ProfilePath: m.ProfilePath})
	}
	b, _ := json.Marshal(out)
	return b
}

// ratingsJSON is a title's age ratings as stored; never null, so a title
// TMDb has none for isn't asked again.
func ratingsJSON(r []tmdb.AgeRating) []byte {
	if r == nil {
		r = []tmdb.AgeRating{}
	}
	b, _ := json.Marshal(r)
	return b
}

// TitlesNeedingRatings implements match.Store.
func (d *DB) TitlesNeedingRatings(ctx context.Context, libraryID int64) ([]match.Title, error) {
	rows, err := d.Pool.Query(ctx, sqlTitlesNeedingRatings, libraryID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []match.Title{}
	for rows.Next() {
		var t match.Title
		if err := rows.Scan(&t.ID, &t.MediaType, &t.Name, &t.Year, &t.TMDbID); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// SaveAgeRatings implements match.Store.
func (d *DB) SaveAgeRatings(ctx context.Context, titleID int64, r []tmdb.AgeRating) error {
	_, err := d.Pool.Exec(ctx, sqlSaveAgeRatings, titleID, ratingsJSON(r))
	return err
}

// TitlesNeedingCredits implements match.Store.
func (d *DB) TitlesNeedingCredits(ctx context.Context, libraryID int64) ([]match.Title, error) {
	rows, err := d.Pool.Query(ctx, sqlTitlesNeedingCredits, libraryID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []match.Title{}
	for rows.Next() {
		var t match.Title
		if err := rows.Scan(&t.ID, &t.MediaType, &t.Name, &t.Year, &t.TMDbID); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// SaveCredits implements match.Store.
func (d *DB) SaveCredits(ctx context.Context, titleID int64, c tmdb.Credits) error {
	_, err := d.Pool.Exec(ctx, sqlSaveCredits, titleID, castJSON(c), c.Directors())
	return err
}

// SaveMatchFailure implements match.Store.
func (d *DB) SaveMatchFailure(ctx context.Context, titleID int64, status, message string) error {
	_, err := d.Pool.Exec(ctx, sqlSaveMatchFailure, titleID, status, message)
	return err
}

// SaveSeason implements match.Store. The season and its episodes are saved
// together, so a failure leaves none of them half-written.
func (d *DB) SaveSeason(ctx context.Context, titleID int64, s tmdb.Season) error {
	tx, err := d.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, sqlSaveSeason, titleID, s.SeasonNumber, s.Name, s.Overview, s.PosterPath, s.AirDate); err != nil {
		return err
	}
	from := s.Source
	if from == "" {
		from = "tmdb"
	}
	for _, e := range s.Episodes {
		if _, err := tx.Exec(ctx, sqlSaveEpisode, titleID, s.SeasonNumber, e.EpisodeNumber, e.Name, e.Overview,
			e.AirDate, e.Runtime, e.StillPath, e.VoteAverage, e.ID, from); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

// ShowsNeedingEpisodes implements match.Store.
func (d *DB) ShowsNeedingEpisodes(ctx context.Context, libraryID int64) ([]match.ShowSeasons, error) {
	rows, err := d.Pool.Query(ctx, sqlShowsNeedingEpisodes, libraryID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []match.ShowSeasons{}
	for rows.Next() {
		var s match.ShowSeasons
		var seasons []int32
		if err := rows.Scan(&s.TitleID, &s.Name, &s.TMDbID, &seasons, &s.Order, &s.TVDBID); err != nil {
			return nil, err
		}
		for _, n := range seasons {
			s.Seasons = append(s.Seasons, int(n))
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// The DB is the music video matcher's store too.
var _ match.MusicVideoStore = (*DB)(nil)

// sqlNewRecording is true while saving a match whose recording differs from
// the one the title had (SET expressions see the row as it was).
const sqlNewRecording = `t.mb_recording_id IS DISTINCT FROM $2`

// MusicVideosToMatch implements match.MusicVideoStore.
func (d *DB) MusicVideosToMatch(ctx context.Context, libraryID int64, all bool) ([]match.MusicVideo, error) {
	rows, err := d.Pool.Query(ctx, `
		SELECT id, COALESCE(artist, ''), name FROM titles
		WHERE library_id = $1 AND media_type = 'musicvideo' AND ($2 OR match_status IN ('unmatched', 'error'))
		ORDER BY sort_name, id`, libraryID, all)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []match.MusicVideo{}
	for rows.Next() {
		var v match.MusicVideo
		if err := rows.Scan(&v.ID, &v.Artist, &v.Song); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// SaveMusicVideoMatch implements match.MusicVideoStore. The title keeps the
// artist and song from its file name; MusicBrainz adds the recording, album
// and year. A new recording is a new cache key, so the cache state starts
// over and the next lookup asks about the new one.
func (d *DB) SaveMusicVideoMatch(ctx context.Context, titleID int64, m match.MusicVideoMatch) error {
	_, err := d.Pool.Exec(ctx, sqlSaveMusicVideoMatch, titleID, m.RecordingID, m.Album, m.Year)
	return err
}

// sqlSaveMusicVideoMatch: the album and year respect locks and the library's
// preference; a new recording resets the cache state (see sqlNewRecording).
var sqlSaveMusicVideoMatch = automaticUpdate([]set{
	{"album", "album", "NULLIF($3, '')"},
	{"album_year", "album", "NULLIF($4::integer, 0)"},
},
	"mb_recording_id = $2",
	"match_status = 'matched'", "match_error = NULL", "matched_at = now()",
	"cache_state = CASE WHEN "+sqlNewRecording+" THEN 'none' ELSE cache_state END",
	// A new recording's genres are filled in again (match.Filler).
	"filled_at = CASE WHEN "+sqlNewRecording+" THEN NULL ELSE filled_at END",
	"cache_version = CASE WHEN "+sqlNewRecording+" THEN 0 ELSE cache_version END",
	"cache_checked_at = CASE WHEN "+sqlNewRecording+" THEN NULL ELSE cache_checked_at END",
	"cache_retry_at = CASE WHEN "+sqlNewRecording+" THEN NULL ELSE cache_retry_at END",
	"cache_error = CASE WHEN "+sqlNewRecording+" THEN NULL ELSE cache_error END",
	"cache_withdrawn = CASE WHEN "+sqlNewRecording+" THEN false ELSE cache_withdrawn END",
	"cache_sources = CASE WHEN "+sqlNewRecording+" THEN NULL ELSE cache_sources END",
	"cache_credits = CASE WHEN "+sqlNewRecording+" THEN NULL ELSE cache_credits END",
	"contributed_hash = CASE WHEN "+sqlNewRecording+" THEN NULL ELSE contributed_hash END",
)

// ShowForOrder implements match.OrderStore.
func (d *DB) ShowForOrder(ctx context.Context, titleID int64) (match.ShowOrder, error) {
	s := match.ShowOrder{TitleID: titleID}
	err := d.Pool.QueryRow(ctx, `
		SELECT media_type, match_status = 'matched', COALESCE(tmdb_id, 0), COALESCE(tvdb_id, 0),
		       COALESCE(episode_order, ''), '*' = ANY(locked_fields)
		FROM titles WHERE id = $1`, titleID).Scan(&s.MediaType, &s.Matched, &s.TMDbID, &s.TVDBID, &s.Order, &s.Locked)
	if errors.Is(err, pgx.ErrNoRows) {
		return s, fmt.Errorf("title %d: %w", titleID, match.ErrNoTitle)
	}
	return s, err
}

// SetTVDBID implements match.OrderStore.
func (d *DB) SetTVDBID(ctx context.Context, titleID int64, id int) error {
	_, err := d.Pool.Exec(ctx, `UPDATE titles SET tvdb_id = $2 WHERE id = $1`, titleID, id)
	return err
}

// SetEpisodeOrder implements match.OrderStore: the order is saved, the
// show's seasons and the details of its episodes are cleared, and episodes
// with no file go, so the new order's fill them.
func (d *DB) SetEpisodeOrder(ctx context.Context, titleID int64, order string) error {
	tx, err := d.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	for _, q := range []string{
		`UPDATE titles SET episode_order = NULLIF($2, ''), updated_at = now() WHERE id = $1`,
		`DELETE FROM episodes e WHERE e.title_id = $1
		   AND NOT EXISTS (SELECT 1 FROM versions v WHERE v.episode_id = e.id)`,
		`UPDATE episodes SET overview = NULL, air_date = NULL, runtime_minutes = NULL, still_path = NULL,
		        rating = NULL, tmdb_id = NULL, details_from = NULL
		 WHERE title_id = $1`,
		`DELETE FROM seasons WHERE title_id = $1`,
		// Seasons the files have stay listed even if the new order lacks them.
		`INSERT INTO seasons (title_id, season_number)
		 SELECT DISTINCT title_id, season_number FROM episodes WHERE title_id = $1
		 ON CONFLICT DO NOTHING`,
	} {
		args := []any{titleID}
		if strings.Contains(q, "$2") {
			args = append(args, order)
		}
		if _, err := tx.Exec(ctx, q, args...); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}
