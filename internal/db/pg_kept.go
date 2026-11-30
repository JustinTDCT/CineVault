package db

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/JustinTDCT/CineVault/internal/catalog"
)

// notKept are the title columns a kept title's details leave out: its IDs,
// what the scanner reads from file names (the new title has its own), and
// the art overrides (kept with the art). Columns starting "cache_" are left
// out too, so the cache looks the title up afresh.
var notKept = []string{
	"id", "library_id", "media_type", "created_at", "updated_at",
	"contributed_hash", "poster_override", "backdrop_override",
}

func keptColumn(c string) bool {
	if strings.HasPrefix(c, "cache_") || strings.HasPrefix(c, "file_") {
		return false
	}
	for _, x := range notKept {
		if c == x {
			return false
		}
	}
	return true
}

const sqlKeepTitles = `
	WITH src AS (
	    SELECT t.id, t.media_type,
	           ARRAY(SELECT DISTINCT v.fingerprint
	                 FROM editions e JOIN versions v ON v.edition_id = e.id
	                 WHERE e.title_id = t.id AND COALESCE(v.fingerprint, '') <> '') AS fps,
	           CASE WHEN $2 AND (t.match_status = 'matched' OR cardinality(t.locked_fields) > 0)
	                THEN (SELECT jsonb_object_agg(j.key, j.value) FROM jsonb_each(to_jsonb(t)) j
	                      WHERE NOT j.key = ANY($5::text[])
	                        AND j.key NOT LIKE 'cache\_%' AND j.key NOT LIKE 'file\_%') END AS details,
	           CASE WHEN $3 THEN t.poster_override END AS poster,
	           CASE WHEN $3 THEN t.backdrop_override END AS backdrop,
	           $4 AND EXISTS (SELECT 1 FROM playback_progress p JOIN versions pv ON pv.id = p.version_id
	                          WHERE p.title_id = t.id AND COALESCE(pv.fingerprint, '') <> '') AS progress
	    FROM titles t
	    WHERE t.library_id = $1
	)
	INSERT INTO kept_titles (media_type, fingerprints, details, poster_override, backdrop_override, old_title_id)
	SELECT media_type, fps, details, poster, backdrop, id
	FROM src
	WHERE cardinality(fps) > 0
	  AND (details IS NOT NULL OR poster IS NOT NULL OR backdrop IS NOT NULL OR progress)
	RETURNING id`

// Each person's progress on the kept titles, with the file it was on.
const sqlKeepProgress = `
	INSERT INTO kept_progress (kept_id, user_id, fingerprint, position_seconds, locator, updated_at)
	SELECT k.id, p.user_id, pv.fingerprint, p.position_seconds, p.locator, p.updated_at
	FROM kept_titles k
	JOIN playback_progress p ON p.title_id = k.old_title_id
	JOIN versions pv ON pv.id = p.version_id
	WHERE k.id = ANY($1::bigint[]) AND COALESCE(pv.fingerprint, '') <> ''`

// Uploads the kept overrides point at.
const sqlKeepArt = `
	INSERT INTO kept_art (kept_id, old_art_id, kind, content_type, data)
	SELECT k.id, a.id, a.kind, a.content_type, a.data
	FROM kept_titles k JOIN title_art a ON a.title_id = k.old_title_id
	WHERE k.id = ANY($1::bigint[])
	  AND '/api/art/' || a.id IN (k.poster_override, k.backdrop_override)`

// DeleteLibrary deletes a library with its titles and everything under them,
// first keeping what keep asks for. It returns catalog.ErrNotFound for an
// unknown library.
func (d *DB) DeleteLibrary(ctx context.Context, id int64, keep catalog.Keep) (catalog.Deleted, error) {
	var out catalog.Deleted
	tx, err := d.Pool.Begin(ctx)
	if err != nil {
		return out, err
	}
	defer tx.Rollback(ctx)

	var name, mediaType string
	var layout []byte
	err = tx.QueryRow(ctx, `SELECT name, media_type, poster_overlays FROM libraries WHERE id = $1 FOR UPDATE`, id).
		Scan(&name, &mediaType, &layout)
	if errors.Is(err, pgx.ErrNoRows) {
		return out, catalog.ErrNotFound
	}
	if err != nil {
		return out, err
	}
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM titles WHERE library_id = $1`, id).Scan(&out.Titles); err != nil {
		return out, err
	}

	if keep.Details || keep.Art || keep.Progress {
		rows, err := tx.Query(ctx, sqlKeepTitles, id, keep.Details, keep.Art, keep.Progress, notKept)
		if err != nil {
			return out, err
		}
		ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
		if err != nil {
			return out, err
		}
		out.Kept = len(ids)
		if keep.Progress && len(ids) > 0 {
			if _, err := tx.Exec(ctx, sqlKeepProgress, ids); err != nil {
				return out, err
			}
		}
		if keep.Art && len(ids) > 0 {
			if _, err := tx.Exec(ctx, sqlKeepArt, ids); err != nil {
				return out, err
			}
		}
	}
	if keep.Overlays && layout != nil {
		if _, err := tx.Exec(ctx, `INSERT INTO kept_overlays (library_name, media_type, layout) VALUES ($1, $2, $3::jsonb)`,
			name, mediaType, string(layout)); err != nil {
			return out, err
		}
		out.KeptOverlays = true
	}
	if _, err := tx.Exec(ctx, `DELETE FROM libraries WHERE id = $1`, id); err != nil {
		return out, err
	}
	return out, tx.Commit(ctx)
}

// Kept reports what deleted libraries left waiting.
func (d *DB) Kept(ctx context.Context) (catalog.Kept, error) {
	out := catalog.Kept{Overlays: []catalog.KeptOverlay{}}
	if err := d.Pool.QueryRow(ctx, `SELECT count(*) FROM kept_titles`).Scan(&out.Titles); err != nil {
		return out, err
	}
	rows, err := d.Pool.Query(ctx, `SELECT library_name, media_type FROM kept_overlays ORDER BY kept_at, id`)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var o catalog.KeptOverlay
		if err := rows.Scan(&o.LibraryName, &o.MediaType); err != nil {
			return out, err
		}
		out.Overlays = append(out.Overlays, o)
	}
	return out, rows.Err()
}

// ForgetKept drops everything deleted libraries left waiting.
func (d *DB) ForgetKept(ctx context.Context) error {
	_, err := d.Pool.Exec(ctx, `DELETE FROM kept_titles; DELETE FROM kept_overlays`)
	return err
}

// takeKeptOverlays gives a new library the overlay layout a deleted library
// of its kind kept (one with the same name first).
func takeKeptOverlays(ctx context.Context, tx pgx.Tx, lib *catalog.Library) error {
	var layout []byte
	err := tx.QueryRow(ctx, `
		WITH k AS (
		    DELETE FROM kept_overlays WHERE id = (
		        SELECT id FROM kept_overlays WHERE media_type = $2
		        ORDER BY lower(library_name) = lower($3) DESC, kept_at DESC, id DESC LIMIT 1)
		    RETURNING layout)
		UPDATE libraries SET poster_overlays = k.layout FROM k WHERE libraries.id = $1
		RETURNING poster_overlays`, lib.ID, lib.MediaType, lib.Name).Scan(&layout)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err == nil {
		lib.PosterOverlays = json.RawMessage(layout)
	}
	return err
}

type keptTitle struct {
	id               int64
	titleID          int64
	details          []byte
	poster, backdrop *string
	restored         bool
}

// restoreKept gives a new file's title what a deleted library kept for the
// same file: its details and art the first time one of its files comes
// back, and playback progress when the file it was on does.
func (d *DB) restoreKept(ctx context.Context, editionID int64, path, fingerprint string) error {
	if fingerprint == "" {
		return nil
	}
	tx, err := d.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	var k keptTitle
	err = tx.QueryRow(ctx, `
		SELECT k.id, e.title_id, k.details, k.poster_override, k.backdrop_override, k.restored
		FROM editions e
		JOIN titles t ON t.id = e.title_id
		JOIN kept_titles k ON k.fingerprints @> ARRAY[$2]::text[] AND k.media_type = t.media_type
		WHERE e.id = $1
		ORDER BY k.kept_at DESC, k.id DESC
		LIMIT 1
		FOR UPDATE OF k`, editionID, fingerprint).Scan(
		&k.id, &k.titleID, &k.details, &k.poster, &k.backdrop, &k.restored)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}

	if !k.restored {
		if err := restoreDetails(ctx, tx, k.titleID, k.details); err != nil {
			return err
		}
		if err := restoreArt(ctx, tx, k); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE kept_titles SET restored = true WHERE id = $1`, k.id); err != nil {
			return err
		}
	}
	// Everyone's progress that was on this file.
	if _, err := tx.Exec(ctx, `
		WITH kp AS (DELETE FROM kept_progress WHERE kept_id = $3 AND fingerprint = $4 RETURNING *)
		INSERT INTO playback_progress (title_id, version_id, position_seconds, locator, updated_at, user_id)
		SELECT $1, v.id, kp.position_seconds, kp.locator, COALESCE(kp.updated_at, now()), kp.user_id
		FROM kp JOIN versions v ON v.path = $2
		ON CONFLICT ((COALESCE(user_id, 0)), title_id) DO NOTHING`, k.titleID, path, k.id, fingerprint); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM kept_titles k WHERE id = $1 AND restored
		AND NOT EXISTS (SELECT 1 FROM kept_progress p WHERE p.kept_id = k.id)`, k.id); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// restoreDetails copies kept columns onto the title. Columns the title no
// longer has (or must not take) are skipped.
func restoreDetails(ctx context.Context, tx pgx.Tx, titleID int64, details []byte) error {
	if details == nil {
		return nil
	}
	var kept map[string]json.RawMessage
	if err := json.Unmarshal(details, &kept); err != nil {
		return err
	}
	rows, err := tx.Query(ctx, `SELECT column_name FROM information_schema.columns
		WHERE table_schema = current_schema() AND table_name = 'titles' ORDER BY ordinal_position`)
	if err != nil {
		return err
	}
	all, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	var cols []string
	for _, c := range all {
		if _, ok := kept[c]; ok && keptColumn(c) {
			cols = append(cols, pgx.Identifier{c}.Sanitize())
		}
	}
	if len(cols) == 0 {
		return nil
	}
	list := strings.Join(cols, ", ")
	_, err = tx.Exec(ctx, "UPDATE titles SET ("+list+") = (SELECT "+list+
		" FROM jsonb_populate_record(NULL::titles, $2::jsonb)), updated_at = now() WHERE id = $1",
		titleID, string(details))
	return err
}

// restoreArt copies kept uploads to the title and sets its chosen poster and
// background, pointing kept /api/art/{id} addresses at the copies.
func restoreArt(ctx context.Context, tx pgx.Tx, k keptTitle) error {
	if k.poster == nil && k.backdrop == nil {
		return nil
	}
	rows, err := tx.Query(ctx, `SELECT old_art_id, kind, content_type, data FROM kept_art WHERE kept_id = $1 ORDER BY id`, k.id)
	if err != nil {
		return err
	}
	type upload struct {
		old               int64
		kind, contentType string
		data              []byte
	}
	ups, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (upload, error) {
		var u upload
		return u, r.Scan(&u.old, &u.kind, &u.contentType, &u.data)
	})
	if err != nil {
		return err
	}
	moved := map[string]string{}
	for _, u := range ups {
		if _, err := tx.Exec(ctx, `DELETE FROM title_art WHERE title_id = $1 AND kind = $2`, k.titleID, u.kind); err != nil {
			return err
		}
		var id int64
		if err := tx.QueryRow(ctx, `INSERT INTO title_art (title_id, kind, content_type, data) VALUES ($1, $2, $3, $4) RETURNING id`,
			k.titleID, u.kind, u.contentType, u.data).Scan(&id); err != nil {
			return err
		}
		moved["/api/art/"+strconv.FormatInt(u.old, 10)] = "/api/art/" + strconv.FormatInt(id, 10)
	}
	url := func(u *string) *string {
		if u == nil {
			return nil
		}
		if strings.HasPrefix(*u, "/api/art/") {
			n, ok := moved[*u]
			if !ok {
				return nil // the upload is gone
			}
			return &n
		}
		return u
	}
	_, err = tx.Exec(ctx, `UPDATE titles SET poster_override = COALESCE($2, poster_override),
		backdrop_override = COALESCE($3, backdrop_override), updated_at = now() WHERE id = $1`,
		k.titleID, url(k.poster), url(k.backdrop))
	return err
}
