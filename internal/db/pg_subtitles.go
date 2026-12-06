package db

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/JustinTDCT/CineVault/internal/catalog"
)

// subtitleFiles are the files the subtitle job looks at: movies and episodes
// matched on TMDb, still on disk, in libraries whose kind isn't private.
const subtitleFiles = `FROM versions v
	JOIN editions e ON e.id = v.edition_id
	JOIN titles t ON t.id = e.title_id
	JOIN libraries l ON l.id = t.library_id
	LEFT JOIN episodes ep ON ep.id = v.episode_id
	WHERE ` + subtitleWhere

const subtitleWhere = `l.media_type IN ('movie', 'tv') AND l.kind NOT IN ('personal', 'adult_clip', 'adult_movie', 'picture')
	  AND t.tmdb_id IS NOT NULL AND v.missing_since IS NULL
	  AND (t.media_type = 'movie' OR ep.id IS NOT NULL)`

// wantedHere is true when some wanted language of the file's library has
// nothing settled for this file: never checked, the file changed, or
// missing and due again. $1 is the server's languages.
const wantedHere = `EXISTS (SELECT 1 FROM unnest(COALESCE(l.subtitle_languages, $1::text[])) lang
	WHERE NOT EXISTS (SELECT 1 FROM subtitle_wants w WHERE w.version_id = v.id AND w.language = lang AND NOT w.forced
	  AND w.checked_size = v.size_bytes AND (w.state <> 'missing' OR w.next_at > now())))`

// SubtitleTargets returns up to limit files with a wanted language to look
// at, newest first.
func (d *DB) SubtitleTargets(ctx context.Context, serverLanguages []string, limit int) ([]catalog.SubtitleTarget, error) {
	rows, err := d.Pool.Query(ctx, `SELECT v.id `+subtitleFiles+` AND `+wantedHere+` ORDER BY v.id DESC LIMIT $2`, serverLanguages, limit)
	if err != nil {
		return nil, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return nil, err
	}
	out := make([]catalog.SubtitleTarget, 0, len(ids))
	for _, id := range ids {
		t, err := d.SubtitleTarget(ctx, id, serverLanguages)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, nil
}

// SubtitleTarget returns one file's details for a subtitle search;
// catalog.ErrNotFound when it isn't a file subtitles can be looked up for.
func (d *DB) SubtitleTarget(ctx context.Context, versionID int64, serverLanguages []string) (catalog.SubtitleTarget, error) {
	var t catalog.SubtitleTarget
	var mediaType string
	var imdb *string
	var season, episode *int
	err := d.Pool.QueryRow(ctx, `SELECT v.id, v.path, v.size_bytes, COALESCE(l.subtitle_languages, $2::text[]), t.media_type,
			t.tmdb_id, t.imdb_id, ep.season_number, ep.episode_number `+subtitleFiles+` AND v.id = $1`, versionID, serverLanguages).
		Scan(&t.VersionID, &t.Path, &t.Size, &t.Languages, &mediaType, &t.TMDbID, &imdb, &season, &episode)
	if errors.Is(err, pgx.ErrNoRows) {
		return t, catalog.ErrNotFound
	}
	if err != nil {
		return t, err
	}
	t.Movie = mediaType == "movie"
	if imdb != nil {
		t.IMDbID = *imdb
	}
	if season != nil && episode != nil {
		t.Season, t.Episode = *season, *episode
	}
	return t, nil
}

// SubtitleWants returns what's known about a file's languages.
func (d *DB) SubtitleWants(ctx context.Context, versionID int64) ([]catalog.SubtitleWant, error) {
	rows, err := d.Pool.Query(ctx, `SELECT version_id, language, forced, state, tries, next_at, checked_size, COALESCE(last_error, '')
		FROM subtitle_wants WHERE version_id = $1 ORDER BY language, forced`, versionID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (catalog.SubtitleWant, error) {
		var w catalog.SubtitleWant
		err := r.Scan(&w.VersionID, &w.Language, &w.Forced, &w.State, &w.Tries, &w.NextAt, &w.CheckedSize, &w.LastError)
		return w, err
	})
}

// SetSubtitleWant records what was found for a file and language.
func (d *DB) SetSubtitleWant(ctx context.Context, w catalog.SubtitleWant) error {
	var lastErr *string
	if w.LastError != "" {
		lastErr = &w.LastError
	}
	_, err := d.Pool.Exec(ctx, `INSERT INTO subtitle_wants (version_id, language, forced, state, tries, next_at, checked_size, last_error)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		ON CONFLICT (version_id, language, forced) DO UPDATE SET state = EXCLUDED.state, tries = EXCLUDED.tries,
		  next_at = EXCLUDED.next_at, checked_size = EXCLUDED.checked_size, last_error = EXCLUDED.last_error, updated_at = now()`,
		w.VersionID, w.Language, w.Forced, w.State, w.Tries, w.NextAt, w.CheckedSize, lastErr)
	return err
}

// ForgetSubtitleWants makes the job look at files again: one file
// (versionID > 0) or every file whose search gave up or is waiting.
func (d *DB) ForgetSubtitleWants(ctx context.Context, versionID int64) error {
	if versionID > 0 {
		_, err := d.Pool.Exec(ctx, `DELETE FROM subtitle_wants WHERE version_id = $1`, versionID)
		return err
	}
	_, err := d.Pool.Exec(ctx, `DELETE FROM subtitle_wants WHERE state <> 'present'`)
	return err
}

// SubtitleDownloads lists a file's downloaded subtitles.
func (d *DB) SubtitleDownloads(ctx context.Context, versionID int64) ([]catalog.SubtitleDownload, error) {
	rows, err := d.Pool.Query(ctx, `SELECT id, version_id, language, forced, sdh, cache_id, release, score, hash_match, path,
			shift_ms, by_hand, created_at FROM subtitle_downloads WHERE version_id = $1 ORDER BY language, forced`, versionID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanSubtitleDownload)
}

func scanSubtitleDownload(r pgx.CollectableRow) (catalog.SubtitleDownload, error) {
	var s catalog.SubtitleDownload
	err := r.Scan(&s.ID, &s.VersionID, &s.Language, &s.Forced, &s.SDH, &s.CacheID, &s.Release, &s.Score, &s.HashMatch, &s.Path,
		&s.ShiftMS, &s.ByHand, &s.CreatedAt)
	return s, err
}

// SaveSubtitleDownload records a download, replacing the file's earlier one
// in the same language (and forced or not); it returns the earlier one's
// path when there was one with a different path, for removing.
func (d *DB) SaveSubtitleDownload(ctx context.Context, s catalog.SubtitleDownload) (catalog.SubtitleDownload, string, error) {
	var old string
	_ = d.Pool.QueryRow(ctx, `SELECT path FROM subtitle_downloads WHERE version_id = $1 AND language = $2 AND forced = $3`,
		s.VersionID, s.Language, s.Forced).Scan(&old)
	err := d.Pool.QueryRow(ctx, `INSERT INTO subtitle_downloads (version_id, language, forced, sdh, cache_id, release, score, hash_match, path, shift_ms, by_hand)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
		ON CONFLICT (version_id, language, forced) DO UPDATE SET sdh = EXCLUDED.sdh, cache_id = EXCLUDED.cache_id, release = EXCLUDED.release,
		  score = EXCLUDED.score, hash_match = EXCLUDED.hash_match, path = EXCLUDED.path, shift_ms = EXCLUDED.shift_ms,
		  by_hand = EXCLUDED.by_hand, created_at = now()
		RETURNING id, created_at`,
		s.VersionID, s.Language, s.Forced, s.SDH, s.CacheID, s.Release, s.Score, s.HashMatch, s.Path, s.ShiftMS, s.ByHand).Scan(&s.ID, &s.CreatedAt)
	if old == s.Path {
		old = ""
	}
	return s, old, err
}

// DeleteSubtitleDownload removes a download's record and returns it, so its
// file can be removed. The language isn't searched for again automatically
// until the file changes.
func (d *DB) DeleteSubtitleDownload(ctx context.Context, versionID, id int64) (catalog.SubtitleDownload, error) {
	rows, err := d.Pool.Query(ctx, `DELETE FROM subtitle_downloads WHERE id = $1 AND version_id = $2 RETURNING id, version_id, language, forced, sdh,
		cache_id, release, score, hash_match, path, shift_ms, by_hand, created_at`, id, versionID)
	if err != nil {
		return catalog.SubtitleDownload{}, err
	}
	s, err := pgx.CollectExactlyOneRow(rows, scanSubtitleDownload)
	if errors.Is(err, pgx.ErrNoRows) {
		return s, catalog.ErrNotFound
	}
	if err != nil {
		return s, err
	}
	_, err = d.Pool.Exec(ctx, `UPDATE subtitle_wants SET state = 'gave_up', last_error = 'removed by hand', updated_at = now()
		WHERE version_id = $1 AND language = $2 AND forced = $3`, versionID, s.Language, s.Forced)
	return s, err
}

// SubtitleCounts is how the subtitle job stands.
func (d *DB) SubtitleCounts(ctx context.Context, serverLanguages []string) (catalog.SubtitleCounts, error) {
	var c catalog.SubtitleCounts
	err := d.Pool.QueryRow(ctx, `SELECT
		(SELECT count(*) FROM subtitle_downloads),
		(SELECT count(*) FROM subtitle_downloads WHERE created_at > date_trunc('day', now())),
		(SELECT count(*) FROM subtitle_wants WHERE state = 'missing'),
		(SELECT count(*) FROM subtitle_wants WHERE state = 'gave_up'),
		(SELECT count(*) `+subtitleFiles+` AND `+wantedHere+` AND NOT EXISTS (SELECT 1 FROM subtitle_wants w WHERE w.version_id = v.id))`,
		serverLanguages).Scan(&c.Downloaded, &c.DownloadedToday, &c.Waiting, &c.GaveUp, &c.ToCheck)
	return c, err
}

// NextSubtitleTry is when the earliest waiting search is due, or nil.
func (d *DB) NextSubtitleTry(ctx context.Context) (*time.Time, error) {
	var t *time.Time
	err := d.Pool.QueryRow(ctx, `SELECT min(next_at) FROM subtitle_wants WHERE state = 'missing'`).Scan(&t)
	return t, err
}

// SetSubtitleShift records how far sync moved a download.
func (d *DB) SetSubtitleShift(ctx context.Context, id int64, ms int) error {
	_, err := d.Pool.Exec(ctx, `UPDATE subtitle_downloads SET shift_ms = $2 WHERE id = $1`, id, ms)
	return err
}
