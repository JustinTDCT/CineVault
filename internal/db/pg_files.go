package db

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/JustinTDCT/CineVault/internal/catalog"
)

// Files moved by hand (editions spec §5, migration 0039). A move sets
// files' editions and the title they're filed under, locks them so scans
// leave them there, carries each person's progress and plays along, and
// removes a title it empties (keeping a snapshot so an undo brings it back
// with the same ID).

func refuse(format string, a ...any) error {
	return catalog.MoveRefused{Reason: fmt.Sprintf(format, a...)}
}

type movingFile struct {
	id          int64
	editionID   int64
	editionType string
	locked      bool
	duration    float64
}

// MoveFiles makes one change to where files are filed.
func (d *DB) MoveFiles(ctx context.Context, req catalog.MoveRequest) (catalog.MoveResult, error) {
	var res catalog.MoveResult
	err := pgx.BeginFunc(ctx, d.Pool, func(tx pgx.Tx) error {
		var lib int64
		var media string
		err := tx.QueryRow(ctx, `SELECT library_id, media_type FROM titles WHERE id = $1 FOR UPDATE`, req.TitleID).Scan(&lib, &media)
		if errors.Is(err, pgx.ErrNoRows) {
			return catalog.ErrNotFound
		} else if err != nil {
			return err
		}
		if !catalog.MediaTypesWithFileMoves[media] {
			return refuse("Files can be moved only in film and music video libraries for now.")
		}
		rows, err := tx.Query(ctx, `
			SELECT v.id, v.edition_id, e.edition_type_id, v.edition_locked, COALESCE(v.duration_seconds, 0)::float8
			FROM versions v JOIN editions e ON e.id = v.edition_id
			WHERE e.title_id = $1 AND (COALESCE(cardinality($2::bigint[]), 0) = 0 OR v.id = ANY($2))
			ORDER BY v.id
			FOR UPDATE OF v`, req.TitleID, req.VersionIDs)
		if err != nil {
			return err
		}
		files, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (movingFile, error) {
			var f movingFile
			return f, r.Scan(&f.id, &f.editionID, &f.editionType, &f.locked, &f.duration)
		})
		if err != nil {
			return err
		}
		if len(files) == 0 || (len(req.VersionIDs) > 0 && len(files) != len(dedupe(req.VersionIDs))) {
			return refuse("Those files aren't in this title.")
		}
		var total int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM versions v JOIN editions e ON e.id = v.edition_id WHERE e.title_id = $1`,
			req.TitleID).Scan(&total); err != nil {
			return err
		}

		if req.EditionTypeID != "" {
			var ok bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM edition_types WHERE id = $1 AND $2 = ANY(media_types))`,
				req.EditionTypeID, media).Scan(&ok); err != nil {
				return err
			}
			if !ok {
				return refuse("That edition isn't on the Edition List for this kind of title.")
			}
		}

		into, created := req.IntoTitleID, false
		switch {
		case into == 0:
			if len(files) == total {
				return refuse("Those are all of this title's files, so there's nothing to split off.")
			}
			if into, err = copyTitle(ctx, tx, req.TitleID); err != nil {
				return fmt.Errorf("make the new title: %w", err)
			}
			created = true
		case into == req.TitleID:
			if req.EditionTypeID == "" {
				return refuse("Choose an edition or another title.")
			}
		default:
			var intoLib int64
			var intoMedia string
			err := tx.QueryRow(ctx, `SELECT library_id, media_type FROM titles WHERE id = $1 FOR UPDATE`, into).Scan(&intoLib, &intoMedia)
			if errors.Is(err, pgx.ErrNoRows) {
				return refuse("That title is no longer there.")
			} else if err != nil {
				return err
			}
			if intoLib != lib || intoMedia != media {
				return refuse("Files can only move to a title in the same library.")
			}
		}

		var batch int64
		if err := tx.QueryRow(ctx, `
			INSERT INTO file_move_batches (library_id, into_title_id, created_title, user_id)
			VALUES ($1, $2, $3, NULLIF($4::bigint, 0)) RETURNING id`, lib, into, created, req.UserID).Scan(&batch); err != nil {
			return err
		}
		var moved []int64
		for _, f := range files {
			typ := req.EditionTypeID
			if typ == "" {
				typ = f.editionType
			}
			if into == req.TitleID && typ == f.editionType {
				continue // already that edition
			}
			ed, err := upsertEditionTx(ctx, tx, into, typ, f.duration)
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE versions SET edition_id = $2, edition_locked = true WHERE id = $1`, f.id, ed); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `
				INSERT INTO file_moves (batch_id, version_id, from_title_id, from_edition_type, from_locked, to_edition_id)
				VALUES ($1, $2, $3, $4, $5, $6)`, batch, f.id, req.TitleID, f.editionType, f.locked, ed); err != nil {
				return err
			}
			if err := dropEmptyEdition(ctx, tx, f.editionID); err != nil {
				return err
			}
			moved = append(moved, f.id)
		}
		if len(moved) == 0 {
			return refuse("Nothing to change: the file is already that edition.")
		}
		if into != req.TitleID {
			if err := carryWatching(ctx, tx, req.TitleID, into, moved); err != nil {
				return err
			}
		}
		if created {
			if err := keepApartTx(ctx, tx, req.TitleID, into); err != nil {
				return err
			}
		}
		removed := false
		if into != req.TitleID && len(moved) == total {
			if err := removeEmptiedTitle(ctx, tx, batch, req.TitleID, into); err != nil {
				return fmt.Errorf("remove the emptied title: %w", err)
			}
			removed = true
		}
		res = catalog.MoveResult{BatchID: batch, TitleID: into, Removed: removed}
		return nil
	})
	return res, err
}

func dedupe(ids []int64) map[int64]bool {
	m := make(map[int64]bool, len(ids))
	for _, id := range ids {
		m[id] = true
	}
	return m
}

func upsertEditionTx(ctx context.Context, tx pgx.Tx, titleID int64, typ string, duration float64) (int64, error) {
	var id int64
	err := tx.QueryRow(ctx, sqlUpsertEdition, titleID, typ, int(duration+0.5)).Scan(&id)
	return id, err
}

// dropEmptyEdition removes an edition left with no files, unless the
// CineVault Cache made it (then it's the "Not in library" placeholder).
func dropEmptyEdition(ctx context.Context, tx pgx.Tx, editionID int64) error {
	_, err := tx.Exec(ctx, `
		DELETE FROM editions e WHERE e.id = $1 AND NOT e.from_cache
		  AND NOT EXISTS (SELECT 1 FROM versions v WHERE v.edition_id = e.id)`, editionID)
	return err
}

// copyTitle makes a new title with everything the given one has (name,
// match, metadata, locks), for files split off from it.
func copyTitle(ctx context.Context, tx pgx.Tx, from int64) (int64, error) {
	var cols string
	if err := tx.QueryRow(ctx, `
		SELECT string_agg(quote_ident(column_name), ', ' ORDER BY ordinal_position)
		FROM information_schema.columns
		WHERE table_schema = current_schema() AND table_name = 'titles'
		  AND column_name NOT IN ('id', 'created_at', 'updated_at')
		  AND is_generated = 'NEVER' AND is_identity = 'NO'`).Scan(&cols); err != nil {
		return 0, err
	}
	var id int64
	err := tx.QueryRow(ctx, `INSERT INTO titles (`+cols+`) SELECT `+cols+` FROM titles WHERE id = $1 RETURNING id`, from).Scan(&id)
	return id, err
}

// carryWatching moves each person's progress on the moved files, their
// plays of them, and their watched marks and watchlist places, from one
// title to another. Where the person already has
// progress on the other title, the newer of the two is kept.
func carryWatching(ctx context.Context, tx pgx.Tx, from, to int64, versions []int64) error {
	if _, err := tx.Exec(ctx, `UPDATE plays SET title_id = $1 WHERE version_id = ANY($2) AND title_id IS DISTINCT FROM $1`,
		to, versions); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `
		WITH moved AS (
		    DELETE FROM playback_progress WHERE title_id = $1 AND version_id = ANY($3)
		    RETURNING version_id, position_seconds, locator, updated_at, user_id
		)
		INSERT INTO playback_progress (title_id, version_id, position_seconds, locator, updated_at, user_id)
		SELECT $2, version_id, position_seconds, locator, updated_at, user_id FROM moved
		ON CONFLICT ((COALESCE(user_id, 0)), title_id) DO UPDATE
		   SET version_id = EXCLUDED.version_id, position_seconds = EXCLUDED.position_seconds,
		       locator = EXCLUDED.locator, updated_at = EXCLUDED.updated_at
		   WHERE playback_progress.updated_at < EXCLUDED.updated_at`, from, to, versions)
	if err != nil {
		return err
	}
	// A film's watched marks and watchlist places go with its files too
	// (copied: the old title may keep other files). A show's episodes stay.
	if _, err := tx.Exec(ctx, `INSERT INTO watched (user_id, title_id, watched_at)
		SELECT user_id, $2, watched_at FROM watched WHERE title_id = $1 AND episode_id IS NULL
		ON CONFLICT DO NOTHING`, from, to); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO watchlist (user_id, title_id, added_at)
		SELECT user_id, $2, added_at FROM watchlist WHERE title_id = $1
		ON CONFLICT DO NOTHING`, from, to)
	return err
}

func keepApartTx(ctx context.Context, tx pgx.Tx, a, b int64) error {
	if a > b {
		a, b = b, a
	}
	_, err := tx.Exec(ctx, `INSERT INTO titles_kept_apart (title_a, title_b) VALUES ($1, $2) ON CONFLICT DO NOTHING`, a, b)
	return err
}

// removedTitle is the snapshot of a title a move emptied and removed.
type removedTitle struct {
	Title    json.RawMessage `json:"title"`
	Editions json.RawMessage `json:"editions"`
	Art      json.RawMessage `json:"art"`
	Aliases  json.RawMessage `json:"aliases"`
	Entries  json.RawMessage `json:"entries"`
}

// removeEmptiedTitle removes a title whose files all moved into another:
// its file name (and names joined into it) lead to the other title from
// now on, so the next scan doesn't make it again; collections it was in by
// hand get the other title. A snapshot goes on the batch for undo.
func removeEmptiedTitle(ctx context.Context, tx pgx.Tx, batch, title, into int64) error {
	var snap removedTitle
	if err := tx.QueryRow(ctx, `
		SELECT to_jsonb(t),
		       COALESCE((SELECT jsonb_agg(to_jsonb(e)) FROM editions e WHERE e.title_id = t.id), '[]'),
		       COALESCE((SELECT jsonb_agg(to_jsonb(a)) FROM title_art a WHERE a.title_id = t.id), '[]'),
		       COALESCE((SELECT jsonb_agg(to_jsonb(x)) FROM title_aliases x WHERE x.title_id = t.id), '[]'),
		       COALESCE((SELECT jsonb_agg(to_jsonb(c)) FROM collection_entries c WHERE c.title_id = t.id), '[]')
		FROM titles t WHERE t.id = $1`, title).Scan(&snap.Title, &snap.Editions, &snap.Art, &snap.Aliases, &snap.Entries); err != nil {
		return err
	}
	raw, err := json.Marshal(snap)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE file_move_batches SET removed_title = $2 WHERE id = $1`, batch, raw); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE title_aliases SET title_id = $1 WHERE title_id = $2`, into, title); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO title_aliases (library_id, file_title, file_year, file_artist, title_id)
		SELECT library_id, file_title, file_year, COALESCE(file_artist, ''), $1 FROM titles WHERE id = $2 AND file_title IS NOT NULL
		ON CONFLICT (library_id, lower(file_title), COALESCE(file_year, 0), lower(file_artist))
		DO UPDATE SET title_id = EXCLUDED.title_id`, into, title); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		UPDATE collection_entries c SET title_id = $1
		WHERE c.title_id = $2
		  AND NOT EXISTS (SELECT 1 FROM collection_entries k WHERE k.collection_id = c.collection_id AND k.title_id = $1)`,
		into, title); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `DELETE FROM titles WHERE id = $1`, title)
	return err
}

// UndoMove undoes a change, if its files are still where it put them.
// titleID is the title the person is looking at, which must be one the
// change touched.
func (d *DB) UndoMove(ctx context.Context, batchID, titleID int64) (catalog.MoveResult, error) {
	var res catalog.MoveResult
	err := pgx.BeginFunc(ctx, d.Pool, func(tx pgx.Tx) error {
		var into *int64
		var created bool
		var removed []byte
		err := tx.QueryRow(ctx, `SELECT into_title_id, created_title, removed_title FROM file_move_batches WHERE id = $1 FOR UPDATE`,
			batchID).Scan(&into, &created, &removed)
		if errors.Is(err, pgx.ErrNoRows) {
			return refuse("That change can't be undone any more.")
		} else if err != nil {
			return err
		}
		type move struct {
			version   int64
			fromTitle int64
			fromType  string
			locked    bool
			toEdition int64
		}
		rows, err := tx.Query(ctx, `
			SELECT m.version_id, m.from_title_id, m.from_edition_type, m.from_locked, m.to_edition_id
			FROM file_moves m WHERE m.batch_id = $1 ORDER BY m.version_id`, batchID)
		if err != nil {
			return err
		}
		moves, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (move, error) {
			var m move
			return m, r.Scan(&m.version, &m.fromTitle, &m.fromType, &m.locked, &m.toEdition)
		})
		if err != nil {
			return err
		}
		if into == nil || len(moves) == 0 {
			return refuse("That change can't be undone any more.")
		}
		touched := *into == titleID
		for _, m := range moves {
			touched = touched || m.fromTitle == titleID
		}
		if !touched {
			return refuse("That change wasn't made to this title.")
		}
		var stale bool
		if err := tx.QueryRow(ctx, `
			SELECT EXISTS (
			    SELECT 1 FROM file_moves m LEFT JOIN versions v ON v.id = m.version_id
			    WHERE m.batch_id = $1 AND (v.id IS NULL OR v.edition_id <> m.to_edition_id
			        OR EXISTS (SELECT 1 FROM file_moves l WHERE l.version_id = m.version_id AND l.batch_id > m.batch_id)))`,
			batchID).Scan(&stale); err != nil {
			return err
		}
		if stale {
			return refuse("Those files have been moved again since, so this can't be undone. Move them by hand instead.")
		}

		if len(removed) > 0 {
			if err := restoreTitle(ctx, tx, *into, removed); err != nil {
				return fmt.Errorf("bring the title back: %w", err)
			}
		}
		back := map[int64][]int64{}
		for _, m := range moves {
			var dur float64
			if err := tx.QueryRow(ctx, `SELECT COALESCE(duration_seconds, 0)::float8 FROM versions WHERE id = $1`, m.version).Scan(&dur); err != nil {
				return err
			}
			ed, err := upsertEditionTx(ctx, tx, m.fromTitle, m.fromType, dur)
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE versions SET edition_id = $2, edition_locked = $3 WHERE id = $1`, m.version, ed, m.locked); err != nil {
				return err
			}
			if err := dropEmptyEdition(ctx, tx, m.toEdition); err != nil {
				return err
			}
			if m.fromTitle != *into {
				back[m.fromTitle] = append(back[m.fromTitle], m.version)
			}
		}
		for from, vs := range back {
			if err := carryWatching(ctx, tx, *into, from, vs); err != nil {
				return err
			}
		}
		if created {
			if _, err := tx.Exec(ctx, `
				DELETE FROM titles t WHERE t.id = $1
				  AND NOT EXISTS (SELECT 1 FROM versions v JOIN editions e ON e.id = v.edition_id WHERE e.title_id = t.id)`,
				*into); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `DELETE FROM file_move_batches WHERE id = $1`, batchID); err != nil {
			return err
		}
		res = catalog.MoveResult{TitleID: moves[0].fromTitle}
		return nil
	})
	return res, err
}

// restoreTitle brings back a title a move removed, with its ID, editions,
// art, file names and collection entries; the names stop leading to the
// title it was merged into.
func restoreTitle(ctx context.Context, tx pgx.Tx, into int64, raw []byte) error {
	var snap removedTitle
	if err := json.Unmarshal(raw, &snap); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO titles OVERRIDING SYSTEM VALUE SELECT * FROM jsonb_populate_record(NULL::titles, $1)`,
		[]byte(snap.Title)); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO editions OVERRIDING SYSTEM VALUE SELECT * FROM jsonb_populate_recordset(NULL::editions, $1)
		ON CONFLICT DO NOTHING`, []byte(snap.Editions)); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO title_art SELECT * FROM jsonb_populate_recordset(NULL::title_art, $1) ON CONFLICT DO NOTHING`,
		[]byte(snap.Art)); err != nil {
		return err
	}
	// The names: the title's own file name and those joined into it.
	if _, err := tx.Exec(ctx, `
		DELETE FROM title_aliases x
		USING (SELECT library_id, file_title, file_year, file_artist FROM jsonb_populate_recordset(NULL::title_aliases, $2)
		       UNION ALL
		       SELECT library_id, file_title, file_year, COALESCE(file_artist, '') FROM jsonb_populate_record(NULL::titles, $3)
		       WHERE file_title IS NOT NULL) k
		WHERE x.title_id = $1 AND x.library_id = k.library_id AND lower(x.file_title) = lower(k.file_title)
		  AND COALESCE(x.file_year, 0) = COALESCE(k.file_year, 0) AND lower(x.file_artist) = lower(k.file_artist)`,
		into, []byte(snap.Aliases), []byte(snap.Title)); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO title_aliases SELECT * FROM jsonb_populate_recordset(NULL::title_aliases, $1) ON CONFLICT DO NOTHING`,
		[]byte(snap.Aliases)); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `
		INSERT INTO collection_entries OVERRIDING SYSTEM VALUE
		SELECT * FROM jsonb_populate_recordset(NULL::collection_entries, $1)
		ON CONFLICT (id) DO UPDATE SET title_id = EXCLUDED.title_id`, []byte(snap.Entries))
	return err
}

// KeepApart records that two titles are different films, so they aren't
// offered for merging again.
func (d *DB) KeepApart(ctx context.Context, a, b int64) error {
	return pgx.BeginFunc(ctx, d.Pool, func(tx pgx.Tx) error { return keepApartTx(ctx, tx, a, b) })
}

// MergeOffers lists the other titles in a title's library matched to the
// same film (TMDb ID), with files, that nobody said to keep apart.
func (d *DB) MergeOffers(ctx context.Context, titleID int64) ([]catalog.MergeOffer, error) {
	rows, err := d.Pool.Query(ctx, `
		SELECT o.id FROM titles t
		JOIN titles o ON o.library_id = t.library_id AND o.media_type = t.media_type AND o.tmdb_id = t.tmdb_id AND o.id <> t.id
		WHERE t.id = $1 AND t.tmdb_id IS NOT NULL AND t.media_type = ANY($2)
		  AND NOT EXISTS (SELECT 1 FROM titles_kept_apart k WHERE k.title_a = least(t.id, o.id) AND k.title_b = greatest(t.id, o.id))
		  AND EXISTS (SELECT 1 FROM versions v JOIN editions e ON e.id = v.edition_id WHERE e.title_id = o.id)
		ORDER BY o.id`, titleID, moveMediaTypes())
	if err != nil {
		return nil, err
	}
	others, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return nil, err
	}
	out := []catalog.MergeOffer{}
	if len(others) == 0 {
		return out, nil
	}
	self, err := d.mergeSide(ctx, titleID)
	if err != nil {
		return nil, err
	}
	if len(self.Files) == 0 {
		return out, nil
	}
	for _, id := range others {
		other, err := d.mergeSide(ctx, id)
		if err != nil {
			return nil, err
		}
		keep, lose := self, other
		if len(other.Files) > len(self.Files) || (len(other.Files) == len(self.Files) && other.TitleID < self.TitleID) {
			keep, lose = other, self
		}
		out = append(out, catalog.MergeOffer{Keep: keep, Lose: lose})
	}
	return out, nil
}

func moveMediaTypes() []string {
	out := make([]string, 0, len(catalog.MediaTypesWithFileMoves))
	for m := range catalog.MediaTypesWithFileMoves {
		out = append(out, m)
	}
	return out
}

func (d *DB) mergeSide(ctx context.Context, titleID int64) (catalog.MergeSide, error) {
	s := catalog.MergeSide{TitleID: titleID, Files: []catalog.MergeFile{}}
	if err := d.Pool.QueryRow(ctx, `SELECT name, COALESCE(year, 0) FROM titles WHERE id = $1`, titleID).Scan(&s.Name, &s.Year); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return s, catalog.ErrNotFound
		}
		return s, err
	}
	rows, err := d.Pool.Query(ctx, `
		SELECT v.id, e.edition_type_id, et.display_name, COALESCE(v.label, ''), COALESCE(v.duration_seconds, 0)::float8
		FROM versions v JOIN editions e ON e.id = v.edition_id JOIN edition_types et ON et.id = e.edition_type_id
		WHERE e.title_id = $1
		ORDER BY et.sort_order, v.id`, titleID)
	if err != nil {
		return s, err
	}
	s.Files, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (catalog.MergeFile, error) {
		var f catalog.MergeFile
		return f, r.Scan(&f.VersionID, &f.EditionTypeID, &f.Edition, &f.Label, &f.DurationSeconds)
	})
	return s, err
}

// MoveTargets lists titles a title's files could move into: the same
// library and kind, by name, with the editions each has files for.
func (d *DB) MoveTargets(ctx context.Context, titleID int64, query string) ([]catalog.MoveTarget, error) {
	q := "%" + strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`).Replace(strings.TrimSpace(query)) + "%"
	rows, err := d.Pool.Query(ctx, `
		SELECT o.id, o.name, COALESCE(o.year, 0),
		       COALESCE(array_agg(DISTINCT et.display_name) FILTER (WHERE et.id IS NOT NULL), '{}')
		FROM titles t
		JOIN titles o ON o.library_id = t.library_id AND o.media_type = t.media_type AND o.id <> t.id
		LEFT JOIN editions e ON e.title_id = o.id AND EXISTS (SELECT 1 FROM versions v WHERE v.edition_id = e.id)
		LEFT JOIN edition_types et ON et.id = e.edition_type_id
		WHERE t.id = $1 AND (o.name ILIKE $2 OR o.file_title ILIKE $2 OR COALESCE(o.original_title, '') ILIKE $2)
		GROUP BY o.id, o.name, o.year, o.sort_name
		ORDER BY lower(o.name) = lower($3) DESC, o.sort_name, o.year
		LIMIT 20`, titleID, q, strings.TrimSpace(query))
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (catalog.MoveTarget, error) {
		var m catalog.MoveTarget
		return m, r.Scan(&m.TitleID, &m.Name, &m.Year, &m.Editions)
	})
}
