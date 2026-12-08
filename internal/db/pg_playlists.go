package db

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"github.com/JustinTDCT/CineVault/internal/catalog"
)

// Playlists (migration 0050; Music spec, decision 2): kept like channels.

const sqlPlaylistCols = `pl.id, pl.name, pl.description, COALESCE(pl.owner_id, 0), COALESCE(u.name, ''), pl.scope, pl.share_with,
	COALESCE((SELECT array_agg(p.user_id ORDER BY p.user_id) FROM playlist_picks p WHERE p.playlist_id = pl.id), '{}'),
	COALESCE((SELECT m.state FROM playlist_members m WHERE m.playlist_id = pl.id AND m.user_id = $1::bigint), ''),
	(SELECT count(*) FROM playlist_items i WHERE i.playlist_id = pl.id),
	COALESCE((SELECT sum(COALESCE((SELECT max(x.duration_seconds) FROM versions x WHERE x.track_id = i.track_id), 0))
	          FROM playlist_items i WHERE i.playlist_id = pl.id), 0)::float8,
	COALESCE((SELECT array_agg(c.title_id) FROM (
	    SELECT tr.title_id, min(i.position) AS first FROM playlist_items i JOIN tracks tr ON tr.id = i.track_id
	    WHERE i.playlist_id = pl.id GROUP BY tr.title_id ORDER BY first LIMIT 4) c), '{}'),
	pl.updated_at`

func scanPlaylist(r pgx.Row) (catalog.Playlist, error) {
	var p catalog.Playlist
	err := r.Scan(&p.ID, &p.Name, &p.Description, &p.OwnerID, &p.OwnerName, &p.Scope, &p.ShareWith, &p.Picks,
		&p.Member, &p.Songs, &p.Seconds, &p.CoverIDs, &p.UpdatedAt)
	return p, err
}

// Playlists lists every playlist with the person's own list entry for each
// (the server picks what the person sees).
func (d *DB) Playlists(ctx context.Context) ([]catalog.Playlist, error) {
	rows, err := d.Pool.Query(ctx, `SELECT `+sqlPlaylistCols+` FROM playlists pl LEFT JOIN users u ON u.id = pl.owner_id
		ORDER BY lower(pl.name), pl.id`, catalog.Person(ctx))
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (catalog.Playlist, error) { return scanPlaylist(r) })
}

// Playlist reads one playlist, or catalog.ErrNotFound.
func (d *DB) Playlist(ctx context.Context, id int64) (catalog.Playlist, error) {
	p, err := scanPlaylist(d.Pool.QueryRow(ctx, `SELECT `+sqlPlaylistCols+` FROM playlists pl LEFT JOIN users u ON u.id = pl.owner_id
		WHERE pl.id = $2`, catalog.Person(ctx), id))
	if errors.Is(err, pgx.ErrNoRows) {
		return p, catalog.ErrNotFound
	}
	return p, err
}

// SavePlaylist creates a playlist (id 0) or changes one; it returns the ID.
func (d *DB) SavePlaylist(ctx context.Context, id int64, e catalog.PlaylistEdit) (int64, error) {
	var owner *int64
	if e.OwnerID != 0 {
		owner = &e.OwnerID
	}
	err := pgx.BeginFunc(ctx, d.Pool, func(tx pgx.Tx) error {
		if id == 0 {
			if err := tx.QueryRow(ctx, `INSERT INTO playlists (name, description, owner_id, scope, share_with)
				VALUES ($1, $2, $3, $4, $5) RETURNING id`, e.Name, e.Description, owner, e.Scope, e.ShareWith).Scan(&id); err != nil {
				return err
			}
		} else {
			tag, err := tx.Exec(ctx, `UPDATE playlists SET name = $2, description = $3, owner_id = $4, scope = $5, share_with = $6,
				updated_at = now() WHERE id = $1`, id, e.Name, e.Description, owner, e.Scope, e.ShareWith)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				return catalog.ErrNotFound
			}
		}
		if _, err := tx.Exec(ctx, `DELETE FROM playlist_picks WHERE playlist_id = $1`, id); err != nil {
			return err
		}
		if e.Scope == catalog.ChannelShared && e.ShareWith == "picked" && len(e.Picks) > 0 {
			if _, err := tx.Exec(ctx, `INSERT INTO playlist_picks (playlist_id, user_id)
				SELECT $1, u.id FROM users u WHERE u.id = ANY($2) ON CONFLICT DO NOTHING`, id, e.Picks); err != nil {
				return err
			}
		}
		return nil
	})
	return id, err
}

// DeletePlaylist removes a playlist.
func (d *DB) DeletePlaylist(ctx context.Context, id int64) error {
	_, err := d.Pool.Exec(ctx, `DELETE FROM playlists WHERE id = $1`, id)
	return err
}

// SetPlaylistMember sets the person's own list entry: "added", "hidden",
// or "" to clear it.
func (d *DB) SetPlaylistMember(ctx context.Context, id int64, state string) error {
	who := catalog.Person(ctx)
	if who == nil {
		return nil
	}
	if state == "" {
		_, err := d.Pool.Exec(ctx, `DELETE FROM playlist_members WHERE playlist_id = $1 AND user_id = $2`, id, *who)
		return err
	}
	_, err := d.Pool.Exec(ctx, `INSERT INTO playlist_members (playlist_id, user_id, state) VALUES ($1, $2, $3)
		ON CONFLICT (playlist_id, user_id) DO UPDATE SET state = EXCLUDED.state`, id, *who, state)
	return err
}

// PlaylistItems are a playlist's entries in order.
func (d *DB) PlaylistItems(ctx context.Context, id int64) ([]catalog.PlaylistItem, error) {
	rows, err := d.Pool.Query(ctx, `SELECT id, track_id FROM playlist_items WHERE playlist_id = $1 ORDER BY position, id`, id)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (catalog.PlaylistItem, error) {
		var it catalog.PlaylistItem
		err := r.Scan(&it.ID, &it.TrackID)
		return it, err
	})
}

// AddPlaylistItems puts songs into a playlist at position (0-based; past
// the end or negative: at the end). Songs that aren't music are skipped.
func (d *DB) AddPlaylistItems(ctx context.Context, id int64, trackIDs []int64, position int) (int, error) {
	added := 0
	err := pgx.BeginFunc(ctx, d.Pool, func(tx pgx.Tx) error {
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM playlist_items WHERE playlist_id = $1`, id).Scan(&n); err != nil {
			return err
		}
		if position < 0 || position > n {
			position = n
		}
		// Renumber 0..n-1, leaving a gap for the new songs.
		if _, err := tx.Exec(ctx, `
			UPDATE playlist_items i SET position = o.rn - 1 + CASE WHEN o.rn - 1 >= $2 THEN $3 ELSE 0 END
			FROM (SELECT id, row_number() OVER (ORDER BY position, id) AS rn FROM playlist_items WHERE playlist_id = $1) o
			WHERE i.id = o.id`, id, position, len(trackIDs)); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `
			INSERT INTO playlist_items (playlist_id, position, track_id)
			SELECT $1, $2 + o.n - 1, o.track_id FROM unnest($3::bigint[]) WITH ORDINALITY AS o(track_id, n)
			WHERE EXISTS (SELECT 1 FROM tracks tr WHERE tr.id = o.track_id)`, id, position, trackIDs)
		if err != nil {
			return err
		}
		added = int(tag.RowsAffected())
		_, err = tx.Exec(ctx, `UPDATE playlists SET updated_at = now() WHERE id = $1`, id)
		return err
	})
	return added, err
}

// RemovePlaylistItem takes one entry out; false when there was none.
func (d *DB) RemovePlaylistItem(ctx context.Context, id, itemID int64) (bool, error) {
	tag, err := d.Pool.Exec(ctx, `DELETE FROM playlist_items WHERE playlist_id = $1 AND id = $2`, id, itemID)
	if err == nil && tag.RowsAffected() > 0 {
		_, err = d.Pool.Exec(ctx, `UPDATE playlists SET updated_at = now() WHERE id = $1`, id)
	}
	return tag.RowsAffected() > 0, err
}

// OrderPlaylist puts the entries in the order given; entries not named go
// after them, as they were.
func (d *DB) OrderPlaylist(ctx context.Context, id int64, itemIDs []int64) error {
	_, err := d.Pool.Exec(ctx, `
		UPDATE playlist_items i SET position = o.rn - 1
		FROM (SELECT id, row_number() OVER (ORDER BY COALESCE(array_position($2::bigint[], id), 2147483647), position, id) AS rn
		      FROM playlist_items WHERE playlist_id = $1) o
		WHERE i.id = o.id`, id, itemIDs)
	if err == nil {
		_, err = d.Pool.Exec(ctx, `UPDATE playlists SET updated_at = now() WHERE id = $1`, id)
	}
	return err
}

// CopyPlaylist makes a person's own copy of a playlist with its songs.
func (d *DB) CopyPlaylist(ctx context.Context, id int64, e catalog.PlaylistEdit) (int64, error) {
	newID, err := d.SavePlaylist(ctx, 0, e)
	if err != nil {
		return 0, err
	}
	_, err = d.Pool.Exec(ctx, `INSERT INTO playlist_items (playlist_id, position, track_id)
		SELECT $2, position, track_id FROM playlist_items WHERE playlist_id = $1`, id, newID)
	return newID, err
}

// TracksByPath finds songs by their files' paths (for M3U import): path →
// track ID.
func (d *DB) TracksByPath(ctx context.Context, paths []string) (map[string]int64, error) {
	rows, err := d.Pool.Query(ctx, `SELECT v.path, v.track_id FROM versions v
		WHERE v.track_id IS NOT NULL AND v.path = ANY($1)`, paths)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int64{}
	for rows.Next() {
		var p string
		var id int64
		if err := rows.Scan(&p, &id); err != nil {
			return nil, err
		}
		out[p] = id
	}
	return out, rows.Err()
}

// TracksByFileName finds songs by file name (the last part of the path),
// for M3U lines written on another machine: name (lower case) → track IDs.
func (d *DB) TracksByFileName(ctx context.Context, names []string) (map[string][]int64, error) {
	rows, err := d.Pool.Query(ctx, `SELECT lower(regexp_replace(v.path, '^.*[/\\]', '')), v.track_id FROM versions v
		WHERE v.track_id IS NOT NULL AND lower(regexp_replace(v.path, '^.*[/\\]', '')) = ANY($1)`, names)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string][]int64{}
	for rows.Next() {
		var n string
		var id int64
		if err := rows.Scan(&n, &id); err != nil {
			return nil, err
		}
		out[n] = append(out[n], id)
	}
	return out, rows.Err()
}

// TrackByArtistTitle finds a song by artist and name (any case); 0 when
// there's none.
func (d *DB) TrackByArtistTitle(ctx context.Context, artist, name string) (int64, error) {
	var id int64
	err := d.Pool.QueryRow(ctx, `
		SELECT tr.id FROM tracks tr JOIN titles t ON t.id = tr.title_id
		WHERE t.media_type = 'music' AND lower(tr.name) = lower($2)
		  AND ($1 = '' OR lower(COALESCE(NULLIF(tr.artist, ''), t.artist)) = lower($1) OR lower(t.artist) = lower($1))
		  AND EXISTS (SELECT 1 FROM versions x WHERE x.track_id = tr.id AND x.missing_since IS NULL)
		ORDER BY tr.id LIMIT 1`, artist, name).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil
	}
	return id, err
}
