package db

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/JustinTDCT/CineVault/internal/catalog"
	"github.com/JustinTDCT/CineVault/internal/dupes"
	"github.com/JustinTDCT/CineVault/internal/phash"
)

// The Duplicates page (migration 0046).

// DupHashes loads the pHashes of the files in the libraries (none: all)
// that have them, and counts the files that don't yet.
func (d *DB) DupHashes(ctx context.Context, libraries []int64) ([]dupes.File, int, error) {
	rows, err := d.Pool.Query(ctx, `
		SELECT v.id, e.title_id, t.library_id, t.media_type,
		       COALESCE(p.duration_seconds, v.duration_seconds::float8, 0), p.quick, p.deep, COALESCE(p.deep_step, 0)::float8
		FROM version_phash p
		JOIN versions v ON v.id = p.version_id
		JOIN editions e ON e.id = v.edition_id
		JOIN titles t ON t.id = e.title_id
		WHERE p.state = 'done' AND p.quick IS NOT NULL AND v.missing_since IS NULL AND p.size_bytes = v.size_bytes
		  AND (COALESCE(cardinality($1::bigint[]), 0) = 0 OR t.library_id = ANY($1))
		ORDER BY v.id`, libraries)
	if err != nil {
		return nil, 0, err
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (dupes.File, error) {
		var f dupes.File
		var quick, deep []byte
		if err := r.Scan(&f.VersionID, &f.TitleID, &f.LibraryID, &f.Kind, &f.Duration, &quick, &deep, &f.DeepStep); err != nil {
			return f, err
		}
		f.Quick, f.Deep = phash.Unpack(quick), phash.Unpack(deep)
		return f, nil
	})
	if err != nil {
		return nil, 0, err
	}
	var unhashed int
	err = d.Pool.QueryRow(ctx, `
		SELECT count(*) FROM versions v
		JOIN editions e ON e.id = v.edition_id JOIN titles t ON t.id = e.title_id
		WHERE v.missing_since IS NULL AND t.media_type IN ('movie', 'tv', 'musicvideo', 'picture')
		  AND (COALESCE(cardinality($1::bigint[]), 0) = 0 OR t.library_id = ANY($1))
		  AND NOT EXISTS (SELECT 1 FROM version_phash p WHERE p.version_id = v.id AND p.state = 'done'
		                  AND p.quick IS NOT NULL AND p.size_bytes = v.size_bytes)`, libraries).Scan(&unhashed)
	return out, unhashed, err
}

// StartDupRun records a run starting.
func (d *DB) StartDupRun(ctx context.Context, libraries []int64) (int64, error) {
	if libraries == nil {
		libraries = []int64{}
	}
	var id int64
	err := d.Pool.QueryRow(ctx, `INSERT INTO duplicate_runs (library_ids) VALUES ($1) RETURNING id`, libraries).Scan(&id)
	return id, err
}

// FinishDupRun saves what a run found, and drops earlier runs.
func (d *DB) FinishDupRun(ctx context.Context, id int64, files, deep, unhashed int, groups []dupes.Group, runErr error) error {
	return pgx.BeginFunc(ctx, d.Pool, func(tx pgx.Tx) error {
		msg := ""
		if runErr != nil {
			msg = runErr.Error()
		}
		if _, err := tx.Exec(ctx, `UPDATE duplicate_runs SET finished_at = now(), error = NULLIF($2, ''), files = $3, deep_files = $4, unhashed = $5
			WHERE id = $1`, id, msg, files, deep, unhashed); err != nil {
			return err
		}
		for _, g := range groups {
			if _, err := tx.Exec(ctx, `INSERT INTO duplicate_groups (run_id, group_key, kind, version_ids, shared) VALUES ($1, $2, $3, $4, NULLIF($5::real, 0))`,
				id, g.Key(), g.Kind, g.Versions, g.Shared); err != nil {
				return err
			}
		}
		if runErr == nil {
			_, err := tx.Exec(ctx, `DELETE FROM duplicate_runs WHERE id < $1`, id)
			return err
		}
		return nil
	})
}

// LatestDupRun is the newest run (finished or not); nil when none.
func (d *DB) LatestDupRun(ctx context.Context) (*catalog.DupRun, error) {
	var r catalog.DupRun
	err := d.Pool.QueryRow(ctx, `SELECT id, library_ids, started_at, finished_at, COALESCE(error, ''), files, deep_files, unhashed
		FROM duplicate_runs ORDER BY id DESC LIMIT 1`).Scan(&r.ID, &r.LibraryIDs, &r.StartedAt, &r.FinishedAt, &r.Error, &r.Files, &r.DeepFiles, &r.Unhashed)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return &r, err
}

// DupGroups lists the groups of the latest finished run, and every group
// with a decision (newest first), each with its files as they are now.
func (d *DB) DupGroups(ctx context.Context) ([]catalog.DupGroup, error) {
	rows, err := d.Pool.Query(ctx, `
		WITH latest AS (SELECT id FROM duplicate_runs WHERE finished_at IS NOT NULL AND error IS NULL ORDER BY id DESC LIMIT 1)
		SELECT g.group_key, g.kind, g.version_ids, COALESCE(g.shared, 0)::float8, NULL::text, NULL::text, NULL::bigint, NULL::jsonb, NULL::text, NULL::timestamptz
		FROM duplicate_groups g JOIN latest ON latest.id = g.run_id
		WHERE NOT EXISTS (SELECT 1 FROM duplicate_decisions x WHERE x.group_key = g.group_key)
		UNION ALL
		SELECT x.group_key, x.kind, x.version_ids, COALESCE((SELECT g.shared FROM duplicate_groups g WHERE g.group_key = x.group_key LIMIT 1), 0)::float8,
		       x.action, x.state, x.keep_version_id, x.failures, x.note, x.decided_at
		FROM duplicate_decisions x`)
	if err != nil {
		return nil, err
	}
	type row struct {
		g             catalog.DupGroup
		action, state *string
		keep          *int64
		failures      []byte
		note          *string
		at            *time.Time
	}
	rs, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (row, error) {
		var x row
		return x, r.Scan(&x.g.Key, &x.g.Kind, &x.g.VersionIDs, &x.g.Shared, &x.action, &x.state, &x.keep, &x.failures, &x.note, &x.at)
	})
	if err != nil {
		return nil, err
	}
	var ids []int64
	for _, x := range rs {
		ids = append(ids, x.g.VersionIDs...)
	}
	files, err := d.DupFiles(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make([]catalog.DupGroup, 0, len(rs))
	for _, x := range rs {
		g := x.g
		for _, id := range g.VersionIDs {
			f, ok := files[id]
			if !ok {
				f = catalog.DupFile{VersionID: id, Gone: true}
			}
			g.Files = append(g.Files, f)
		}
		g.Keep = catalog.SuggestKeep(g.Kind, g.Files)
		g.CanMerge, g.MergeNote = catalog.MergeCheck(g.Kind, g.Files)
		g.CanDelete = g.Kind != "cut"
		if x.action != nil {
			dec := &catalog.DupDecision{Action: *x.action, State: *x.state, Note: *x.note, DecidedAt: *x.at}
			if x.keep != nil {
				dec.Keep = *x.keep
				g.Keep = *x.keep
			}
			_ = json.Unmarshal(x.failures, &dec.Failures)
			// A file deleted by hand since is no longer waiting.
			left := dec.Failures[:0]
			for _, f := range dec.Failures {
				if df, ok := files[f.VersionID]; ok && !df.Missing {
					left = append(left, f)
				}
			}
			dec.Failures = left
			if dec.State == "delete_failed" && len(left) == 0 {
				dec.State = "done"
			}
			g.Decision = dec
		}
		out = append(out, g)
	}
	return out, nil
}

// DupFiles reads files by version ID as the Duplicates page shows them;
// versions gone are left out.
func (d *DB) DupFiles(ctx context.Context, ids []int64) (map[int64]catalog.DupFile, error) {
	out := map[int64]catalog.DupFile{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := d.Pool.Query(ctx, `
		SELECT v.id, t.id, t.name, COALESCE(t.year, 0), t.media_type, l.id, l.name,
		       CASE WHEN (SELECT count(*) FROM editions x WHERE x.title_id = t.id) > 1 OR NOT et.is_default
		            THEN et.display_name ELSE '' END,
		       COALESCE(ep.season_number, 0), COALESCE(ep.episode_number, 0),
		       v.path, v.size_bytes, COALESCE(v.width, 0), COALESCE(v.height, 0), COALESCE(v.hdr, ''), COALESCE(v.video_codec, ''),
		       COALESCE(v.bitrate, 0), COALESCE(v.duration_seconds, 0)::float8, v.missing_since IS NOT NULL
		FROM versions v
		JOIN editions e ON e.id = v.edition_id
		JOIN edition_types et ON et.id = e.edition_type_id
		JOIN titles t ON t.id = e.title_id
		JOIN libraries l ON l.id = t.library_id
		LEFT JOIN episodes ep ON ep.id = v.episode_id
		WHERE v.id = ANY($1)`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var f catalog.DupFile
		if err := rows.Scan(&f.VersionID, &f.TitleID, &f.TitleName, &f.Year, &f.MediaType, &f.LibraryID, &f.LibraryName,
			&f.Edition, &f.Season, &f.Episode, &f.Path, &f.SizeBytes, &f.Width, &f.Height, &f.HDR, &f.VideoCodec,
			&f.Bitrate, &f.Duration, &f.Missing); err != nil {
			return nil, err
		}
		out[f.VersionID] = f
	}
	return out, rows.Err()
}

// DecideDup records what was done with a group (replacing what was).
func (d *DB) DecideDup(ctx context.Context, g catalog.DupGroup, dec catalog.DupDecision) error {
	failures, err := json.Marshal(dec.Failures)
	if err != nil {
		return err
	}
	if dec.Failures == nil {
		failures = []byte("[]")
	}
	if dec.State == "" {
		dec.State = "done"
	}
	var keep *int64
	if dec.Keep != 0 {
		keep = &dec.Keep
	}
	_, err = d.Pool.Exec(ctx, `
		INSERT INTO duplicate_decisions (group_key, kind, version_ids, action, keep_version_id, state, failures, note, user_id)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9::bigint)
		ON CONFLICT (group_key) DO UPDATE SET action = EXCLUDED.action, keep_version_id = EXCLUDED.keep_version_id,
		    state = EXCLUDED.state, failures = EXCLUDED.failures, note = EXCLUDED.note, user_id = EXCLUDED.user_id, decided_at = now()`,
		g.Key, g.Kind, g.VersionIDs, dec.Action, keep, dec.State, failures, dec.Note, catalog.Person(ctx))
	return err
}

// ForgetDupDecision puts a group back to be decided (Show again).
func (d *DB) ForgetDupDecision(ctx context.Context, key string) error {
	_, err := d.Pool.Exec(ctx, `DELETE FROM duplicate_decisions WHERE group_key = $1`, key)
	return err
}

// LibraryFolders returns a library's folders, for checking a file to
// delete is inside one.
func (d *DB) LibraryFolders(ctx context.Context, libraryID int64) ([]string, error) {
	var paths []string
	err := d.Pool.QueryRow(ctx, `SELECT paths FROM libraries WHERE id = $1`, libraryID).Scan(&paths)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, catalog.ErrNotFound
	}
	return paths, err
}

// ForgetDeletedFile removes a file deleted from disk: a place saved on it
// moves to the copy kept when that's in the same title (else it goes);
// an edition left with no files goes (unless the cache knows it); a title
// left with no files goes.
func (d *DB) ForgetDeletedFile(ctx context.Context, versionID, keepID int64) error {
	return pgx.BeginFunc(ctx, d.Pool, func(tx pgx.Tx) error {
		var title, edition int64
		err := tx.QueryRow(ctx, `SELECT e.title_id, e.id FROM versions v JOIN editions e ON e.id = v.edition_id WHERE v.id = $1`, versionID).Scan(&title, &edition)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		} else if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE playback_progress pp SET version_id = $2
			WHERE pp.version_id = $1 AND EXISTS (SELECT 1 FROM versions k JOIN editions ke ON ke.id = k.edition_id WHERE k.id = $2 AND ke.title_id = pp.title_id)
			  AND NOT EXISTS (SELECT 1 FROM playback_progress o WHERE o.title_id = pp.title_id AND o.version_id = $2
			                  AND o.user_id IS NOT DISTINCT FROM pp.user_id)`, versionID, keepID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM versions WHERE id = $1`, versionID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM editions e WHERE e.id = $1 AND NOT e.from_cache
			AND NOT EXISTS (SELECT 1 FROM versions v WHERE v.edition_id = e.id)`, edition); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `DELETE FROM titles t WHERE t.id = $1
			AND NOT EXISTS (SELECT 1 FROM editions e JOIN versions v ON v.edition_id = e.id WHERE e.title_id = t.id)`, title)
		return err
	})
}
