package db

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// JoinAlbums joins albums in a library that were matched to the same
// MusicBrainz release group: the same album filed twice, for example a box
// set's disc or a remix next to the original. The oldest title is kept. The
// others' editions, tracks and files move to it (a copy of an edition it
// already has becomes another version of that edition's tracks), their
// uploaded art moves when the kept album has none of that kind, and their
// file keys become title_aliases so the next scan files those songs on the
// kept album. Then they are deleted. libraryID 0 joins in every library. It
// returns how many titles were joined into others.
func (d *DB) JoinAlbums(ctx context.Context, libraryID int64) (int, error) {
	rows, err := d.Pool.Query(ctx, `
		SELECT array_agg(id ORDER BY id) FROM titles
		WHERE media_type = 'music' AND mb_release_group_id IS NOT NULL
		  AND ($1::bigint = 0 OR library_id = $1)
		GROUP BY library_id, mb_release_group_id
		HAVING count(*) > 1`, libraryID)
	if err != nil {
		return 0, err
	}
	groups, err := pgx.CollectRows(rows, pgx.RowTo[[]int64])
	if err != nil {
		return 0, err
	}
	joined := 0
	for _, ids := range groups {
		err := pgx.BeginFunc(ctx, d.Pool, func(tx pgx.Tx) error {
			for _, lose := range ids[1:] {
				if err := joinTitle(ctx, tx, ids[0], lose); err != nil {
					return fmt.Errorf("join album %d into %d: %w", lose, ids[0], err)
				}
			}
			return nil
		})
		if err != nil {
			return joined, err
		}
		joined += len(ids) - 1
	}
	return joined, nil
}

func joinTitle(ctx context.Context, tx pgx.Tx, keep, lose int64) error {
	// Editions: one the kept album has takes the files; others move.
	if _, err := tx.Exec(ctx, `
		WITH pairs AS (
		    SELECT l.id AS lose_id, k.id AS keep_id
		    FROM editions l JOIN editions k ON k.title_id = $1 AND k.edition_type_id = l.edition_type_id
		    WHERE l.title_id = $2
		)
		UPDATE versions v SET edition_id = p.keep_id FROM pairs p WHERE v.edition_id = p.lose_id`, keep, lose); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		DELETE FROM editions l
		WHERE l.title_id = $2 AND EXISTS (SELECT 1 FROM editions k WHERE k.title_id = $1 AND k.edition_type_id = l.edition_type_id)`,
		keep, lose); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE editions SET title_id = $1 WHERE title_id = $2`, keep, lose); err != nil {
		return err
	}

	// Tracks, one at a time in disc order, matched the way a scan matches
	// them: same disc, number and name; else the same number and name on
	// another disc when the kept album has no such disc.
	rows, err := tx.Query(ctx, `SELECT id, disc_number, track_number, name FROM tracks WHERE title_id = $1 ORDER BY disc_number, track_number, id`, lose)
	if err != nil {
		return err
	}
	type track struct {
		id           int64
		disc, number int
		name         string
	}
	tracks, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (track, error) {
		var t track
		return t, r.Scan(&t.id, &t.disc, &t.number, &t.name)
	})
	if err != nil {
		return err
	}
	for _, t := range tracks {
		var into int64
		err := tx.QueryRow(ctx, `
			SELECT id FROM (
			    SELECT id, 0 AS pri FROM tracks
			    WHERE title_id = $1 AND disc_number = $2 AND track_number = $3 AND lower(name) = lower($4)
			    UNION ALL
			    SELECT id, 1 FROM (`+sqlFindTrackOtherDisc+`) other
			) found
			ORDER BY pri
			LIMIT 1`, keep, t.disc, t.number, t.name).Scan(&into)
		switch {
		case err == nil:
			if _, err := tx.Exec(ctx, `UPDATE versions SET track_id = $1 WHERE track_id = $2`, into, t.id); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `DELETE FROM tracks WHERE id = $1`, t.id); err != nil {
				return err
			}
		case errors.Is(err, pgx.ErrNoRows):
			if _, err := tx.Exec(ctx, `UPDATE tracks SET title_id = $1 WHERE id = $2`, keep, t.id); err != nil {
				return err
			}
		default:
			return err
		}
	}

	// Uploaded art the kept album lacks, and what it hasn't got of the rest.
	if _, err := tx.Exec(ctx, `
		UPDATE title_art a SET title_id = $1
		WHERE a.title_id = $2 AND NOT EXISTS (SELECT 1 FROM title_art k WHERE k.title_id = $1 AND k.kind = a.kind)`,
		keep, lose); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		UPDATE titles k SET
		    genres            = CASE WHEN cardinality(k.genres) = 0 THEN l.genres ELSE k.genres END,
		    poster_override   = COALESCE(k.poster_override, l.poster_override),
		    backdrop_override = COALESCE(k.backdrop_override, l.backdrop_override)
		FROM titles l WHERE k.id = $1 AND l.id = $2`, keep, lose); err != nil {
		return err
	}

	// The joined title's file key, and any keys joined into it, now lead to
	// the kept album.
	if _, err := tx.Exec(ctx, `UPDATE title_aliases SET title_id = $1 WHERE title_id = $2`, keep, lose); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO title_aliases (library_id, file_title, file_year, file_artist, title_id)
		SELECT library_id, file_title, file_year, COALESCE(file_artist, ''), $1 FROM titles WHERE id = $2 AND file_title IS NOT NULL
		ON CONFLICT (library_id, lower(file_title), COALESCE(file_year, 0), lower(file_artist))
		DO UPDATE SET title_id = EXCLUDED.title_id`, keep, lose); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `DELETE FROM titles WHERE id = $1`, lose)
	return err
}
