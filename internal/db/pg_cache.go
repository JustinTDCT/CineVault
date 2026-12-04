package db

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/JustinTDCT/CineVault/internal/cachesync"
	"github.com/JustinTDCT/CineVault/internal/catalog"
	"github.com/JustinTDCT/CineVault/pkg/cacheapi"
)

const (
	sqlSetCacheState = `
		UPDATE titles SET cache_state = $2, cache_retry_at = $3, cache_error = NULLIF($4, ''),
		       cache_checked_at = now()
		WHERE id = $1`

	sqlApplyTitle = `
		UPDATE titles SET cache_state = 'cached', cache_version = $2, cache_withdrawn = $3,
		       cache_sources = $4, cache_credits = $5, cache_extra = $6, cache_checked_at = now(), cache_retry_at = NULL, cache_error = NULL
		WHERE id = $1`

	// A published edition: update it, or add it as a placeholder ($3) when the
	// library doesn't have it.
	sqlApplyEdition = `
		INSERT INTO editions (title_id, edition_type_id, from_cache, cache_display_name, cache_runtime_min,
		                      cache_runtime_sources, cache_difference_short, cache_difference_full,
		                      cache_confidence, cache_status, cache_facts)
		SELECT $1, $2, true, NULLIF($4, ''), NULLIF($5::integer, 0), $6, NULLIF($7, ''), $8, NULLIF($9, ''), 'published', $10
		WHERE EXISTS (SELECT 1 FROM edition_types WHERE id = $2) -- skip editions newer than our Edition List
		  AND ($3 OR EXISTS (SELECT 1 FROM editions WHERE title_id = $1 AND edition_type_id = $2))
		ON CONFLICT (title_id, edition_type_id) DO UPDATE SET
		    cache_display_name = EXCLUDED.cache_display_name, cache_runtime_min = EXCLUDED.cache_runtime_min,
		    cache_runtime_sources = EXCLUDED.cache_runtime_sources,
		    cache_difference_short = EXCLUDED.cache_difference_short,
		    cache_difference_full = EXCLUDED.cache_difference_full,
		    cache_confidence = EXCLUDED.cache_confidence, cache_status = 'published',
		    cache_facts = EXCLUDED.cache_facts`

	// A withdrawn edition keeps what it had and is marked "No longer verified".
	sqlWithdrawEdition = `UPDATE editions SET cache_status = 'withdrawn' WHERE title_id = $1 AND edition_type_id = $2`

	sqlSetContributed = `UPDATE titles SET contributed_hash = $2 WHERE id = $1`

	sqlGetSetting  = `SELECT value FROM settings WHERE key = $1`
	sqlSaveSetting = `
		INSERT INTO settings (key, value) VALUES ($1, $2)
		ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_at = now()`
)

// sqlCacheKind is a title's cache kind: its media type, except that an
// album's kind is "album" (cacheapi.KindForMediaType).
const sqlCacheKind = `CASE t.media_type WHEN 'music' THEN 'album' ELSE t.media_type END`

// sqlProviderID is a title's ID with the provider its kind uses
// (cacheapi.ProviderFor), as text; NULL when the title has none, and for
// titles of personal and adult libraries, which never go to the cache
// (lookups, sharing or reports).
const sqlProviderID = `CASE
		WHEN NOT (` + notPrivate + `) THEN NULL
		WHEN t.media_type IN ('movie', 'tv') THEN t.tmdb_id::text
		WHEN t.media_type = 'musicvideo' THEN t.mb_recording_id
		WHEN t.media_type = 'music' THEN t.mb_release_group_id
		WHEN t.media_type IN ('book', 'audiobook') THEN t.ol_work_id
		WHEN t.media_type = 'comic' THEN t.comicvine_id::text
	END`

// Matched titles of every kind with a provider ID: everything the cache can
// know about.
var sqlCacheItems = `
	SELECT t.id, ` + sqlCacheKind + `, ` + sqlProviderID + `, t.name, t.cache_state, t.cache_version,
	       COALESCE(t.cache_retry_at, 'epoch'::timestamptz), COALESCE(t.contributed_hash, ''),
	       CASE WHEN t.media_type = 'comic' THEN (
	           SELECT max(v.file_age)::int FROM versions v JOIN editions e ON e.id = v.edition_id
	           WHERE e.title_id = t.id AND v.missing_since IS NULL) END,
	       CASE WHEN t.media_type IN ('music', 'musicvideo') THEN (
	           SELECT jsonb_agg(jsonb_build_object('mbid', r, 'explicit', x) ORDER BY r) FROM (
	               SELECT ` + sqlRecordingOf + ` AS r, bool_or(v.explicit) AS x
	               FROM versions v JOIN editions e ON e.id = v.edition_id
	               WHERE e.title_id = t.id AND v.missing_since IS NULL AND v.explicit IS NOT NULL
	                 AND ` + sqlRecordingOf + ` IS NOT NULL
	               GROUP BY 1 LIMIT ` + fmt.Sprint(cacheapi.MaxRecordingMarks) + `) m) END
	FROM titles t
	WHERE t.match_status = 'matched' AND ` + sqlProviderID + ` IS NOT NULL
	ORDER BY t.id`

// Editions with a file present, in Edition List order, with the longest file
// (a movie's runtime) and the total of their tracks or parts (an album's or
// an audiobook's length; formats of one track count once).
var sqlCacheOwned = `
	SELECT e.title_id, e.edition_type_id, COALESCE(max(x.secs), 0)::float8, COALESCE(sum(x.secs), 0)::float8
	FROM editions e
	JOIN titles t ON t.id = e.title_id
	JOIN edition_types et ON et.id = e.edition_type_id
	JOIN LATERAL (
	    SELECT COALESCE(v.track_id, -v.id) AS unit, max(v.duration_seconds) AS secs
	    FROM versions v
	    WHERE v.edition_id = e.id AND v.missing_since IS NULL
	    GROUP BY 1) x ON true
	WHERE ` + sqlProviderID + ` IS NOT NULL
	GROUP BY e.title_id, e.edition_type_id, et.sort_order
	ORDER BY e.title_id, et.sort_order`

var sqlTitleCacheKey = `SELECT ` + sqlCacheKind + `, COALESCE(` + sqlProviderID + `, '') FROM titles t WHERE t.id = $1`

// CacheItems implements cachesync.Store.
func (d *DB) CacheItems(ctx context.Context) ([]cachesync.Item, error) {
	rows, err := d.Pool.Query(ctx, sqlCacheItems)
	if err != nil {
		return nil, err
	}
	var items []cachesync.Item
	index := map[int64]int{}
	for rows.Next() {
		var it cachesync.Item
		var kind, providerID string
		if err := rows.Scan(&it.TitleID, &kind, &providerID, &it.Name, &it.State, &it.Version, &it.RetryAt, &it.ContributedHash, &it.FileAge, &it.Recordings); err != nil {
			rows.Close()
			return nil, err
		}
		if it.Key = cacheapi.KeyFor(kind, providerID); it.Key.Validate() != nil {
			continue // an ID the cache wouldn't accept (hand-edited, say)
		}
		index[it.TitleID] = len(items)
		items = append(items, it)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows, err = d.Pool.Query(ctx, sqlCacheOwned)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var e cacheapi.ContributeEdition
		var longest, total float64
		if err := rows.Scan(&id, &e.Edition, &longest, &total); err != nil {
			return nil, err
		}
		i, ok := index[id]
		if !ok {
			continue
		}
		// A movie or a music video runs as long as its file; an album or an
		// audiobook as its tracks or parts together. A show's edition holds
		// many episodes, and books and comics have no running time.
		switch items[i].Key.Kind {
		case cacheapi.KindMovie, cacheapi.KindMusicVideo:
			e.RuntimeMin = min(cacheapi.MaxRuntimeMin, int(math.Round(longest/60)))
		case cacheapi.KindAlbum, cacheapi.KindAudiobook:
			e.RuntimeMin = min(cacheapi.MaxRuntimeMin, int(math.Round(total/60)))
		}
		items[i].Owned = append(items[i].Owned, e)
	}
	return items, rows.Err()
}

// SetCacheState implements cachesync.Store.
func (d *DB) SetCacheState(ctx context.Context, titleID int64, state string, retryAt time.Time, msg string) error {
	var retry any
	if !retryAt.IsZero() {
		retry = retryAt
	}
	_, err := d.Pool.Exec(ctx, sqlSetCacheState, titleID, state, retry, msg)
	return err
}

// ApplyRecord implements cachesync.Store: it records what the cache knows
// about each edition, adds editions a movie's library doesn't have as
// placeholders, and never removes anything (cache spec §7).
func (d *DB) ApplyRecord(ctx context.Context, titleID int64, rec cacheapi.Record) error {
	sources, err := json.Marshal(rec.Sources)
	if err != nil {
		return err
	}
	tx, err := d.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	placeholders := rec.Key.Kind == cacheapi.KindMovie
	for _, e := range rec.Editions {
		if e.Status == cacheapi.EditionWithdrawn {
			if _, err := tx.Exec(ctx, sqlWithdrawEdition, titleID, e.Edition); err != nil {
				return err
			}
			continue
		}
		var full []byte
		if len(e.DifferenceFull) > 0 {
			if full, err = json.Marshal(e.DifferenceFull); err != nil {
				return err
			}
		}
		var facts []byte // how well each fact is backed (cache decision 24); NULL for older records
		if len(e.Facts) > 0 {
			if facts, err = json.Marshal(e.Facts); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, sqlApplyEdition, titleID, e.Edition, placeholders, e.DisplayName, e.RuntimeMin,
			e.RuntimeSources, e.DifferenceShort, full, e.Confidence, facts); err != nil {
			return err
		}
	}
	var credits []byte // a music video's credits; NULL for anything else, or once withdrawn
	if c := rec.Credits; c != nil && rec.Status == cacheapi.StatusReady {
		if credits, err = json.Marshal(catalog.TitleCredits{Song: c.Song, Artist: c.Artist, Album: c.Album, Year: c.Year,
			Label: c.Label, Director: c.Director, Confidence: c.Confidence}); err != nil {
			return err
		}
	}
	// The combined record (decision 0004): its details over the title's own
	// fields, unless edited or locked; the rest kept for subscribers.
	var extra []byte
	if d := rec.Details; d != nil && rec.Status == cacheapi.StatusReady {
		if err := applyDetails(ctx, tx, titleID, d); err != nil {
			return err
		}
	}
	if rec.Status == cacheapi.StatusReady {
		x := catalog.CacheExtra{Ratings: rec.Ratings, Artwork: rec.Artwork}
		if d := rec.Details; d != nil {
			x.Awards, x.Network, x.Status, x.Writers, x.Creators = d.Awards, d.Network, d.Status, d.Writers, d.Creators
			x.Studios, x.Countries, x.Languages, x.ContentRatings = d.Studios, d.Countries, d.Languages, d.ContentRatings
			x.Label, x.Pages, x.ISBNs, x.ExternalIDs = d.Label, d.Pages, d.ISBNs, d.ExternalIDs
			if rec.Key.Kind != cacheapi.KindMovie && rec.Key.Kind != cacheapi.KindTV {
				x.MinAge = d.MinAge
			}
			x.Recordings = d.Recordings
		}
		if !x.Empty() {
			if extra, err = json.Marshal(x); err != nil {
				return err
			}
		}
	}
	if _, err := tx.Exec(ctx, sqlApplyTitle, titleID, rec.RecordVersion, rec.Status == cacheapi.StatusWithdrawn, sources, credits, extra); err != nil {
		return err
	}
	// Explicit and clean marks for its recordings reach the files that
	// carry no mark of their own.
	if _, err := tx.Exec(ctx, sqlApplySharedMarks+` AND v.edition_id IN (SELECT id FROM editions WHERE title_id = $1)`, titleID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// SetContributed implements cachesync.Store.
func (d *DB) SetContributed(ctx context.Context, hashes map[int64]string) error {
	tx, err := d.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	for id, h := range hashes {
		if _, err := tx.Exec(ctx, sqlSetContributed, id, h); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

// Setting reads a setting into v; ok is false when it isn't set.
func (d *DB) Setting(ctx context.Context, key string, v any) (bool, error) {
	var raw []byte
	err := d.Pool.QueryRow(ctx, sqlGetSetting, key).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, json.Unmarshal(raw, v)
}

// SaveSetting stores a setting as JSON.
func (d *DB) SaveSetting(ctx context.Context, key string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = d.Pool.Exec(ctx, sqlSaveSetting, key, b)
	return err
}

// TitleCacheKey returns the cache key of a matched movie or show, or
// catalog-style not found when the title has none.
func (d *DB) TitleCacheKey(ctx context.Context, titleID int64) (cacheapi.Key, bool, error) {
	var kind, providerID string
	err := d.Pool.QueryRow(ctx, sqlTitleCacheKey, titleID).Scan(&kind, &providerID)
	if errors.Is(err, pgx.ErrNoRows) {
		return cacheapi.Key{}, false, nil
	}
	if err != nil {
		return cacheapi.Key{}, false, err
	}
	k := cacheapi.KeyFor(kind, providerID)
	return k, providerID != "" && k.Validate() == nil, nil
}

// applyDetails writes a cache record's details into the title's fields with
// the rules of every automatic write: a field edited or locked by a person
// keeps its value, and so does one the library takes from its files.
func applyDetails(ctx context.Context, tx pgx.Tx, titleID int64, d *cacheapi.Details) error {
	release := ""
	if len(d.ReleaseDate) == 10 {
		release = d.ReleaseDate
	}
	var cast []byte
	if len(d.Cast) > 0 {
		cm := make([]catalog.CastMember, 0, len(d.Cast))
		for _, c := range d.Cast {
			cm = append(cm, catalog.CastMember{Name: c.Name, Character: c.Character})
		}
		var err error
		if cast, err = json.Marshal(cm); err != nil {
			return err
		}
	}
	collID, collName := 0, ""
	if d.Collection != nil {
		collID, collName = d.Collection.TMDbID, d.Collection.Name
	}
	_, err := tx.Exec(ctx, sqlApplyDetails, titleID, d.OriginalTitle, d.Overview, d.Tagline, release, d.RuntimeMin,
		d.Genres, collID, collName, cast, d.Directors, d.ExternalIDs[cacheapi.IDIMDb])
	return err
}
