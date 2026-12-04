package db

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/JustinTDCT/CineVault/internal/catalog"
)

// Collections loads collections (all, or the one with id) with their custom
// orders and entries, each entry with the titles that are it: the titles
// with its TMDb ID and kind in any library, or its own title.
func (d *DB) Collections(ctx context.Context, id int64) ([]catalog.Collection, error) {
	rows, err := d.Pool.Query(ctx, `
		SELECT id, name, description, COALESCE(tmdb_collection_id, 0), display, default_order,
		       poster_url, backdrop_url, created_at
		FROM collections WHERE $1::bigint = 0 OR id = $1 ORDER BY lower(name), id`, id)
	if err != nil {
		return nil, err
	}
	var cs []catalog.Collection
	at := map[int64]int{}
	for rows.Next() {
		var c catalog.Collection
		if err := rows.Scan(&c.ID, &c.Name, &c.Description, &c.TMDbCollectionID, &c.Display, &c.DefaultOrder,
			&c.PosterURL, &c.BackdropURL, &c.CreatedAt); err != nil {
			rows.Close()
			return nil, err
		}
		c.Orders = []catalog.CollectionOrder{}
		at[c.ID] = len(cs)
		cs = append(cs, c)
	}
	rows.Close()
	if err := rows.Err(); err != nil || len(cs) == 0 {
		return cs, err
	}

	rows, err = d.Pool.Query(ctx, `
		SELECT e.id, e.collection_id, e.kind, COALESCE(e.tmdb_id, 0), COALESCE(e.title_id, 0), e.name,
		       COALESCE(e.year, 0), COALESCE(to_char(e.release_date, 'YYYY-MM-DD'), ''), e.poster_url, e.overview, e.added_at,
		       COALESCE((SELECT array_agg(t.id ORDER BY t.id) FROM titles t
		                 WHERE ((e.title_id = t.id) OR (e.tmdb_id IS NOT NULL AND t.tmdb_id = e.tmdb_id AND t.media_type = e.kind))
		                   AND EXISTS (SELECT 1 FROM editions ed WHERE ed.title_id = t.id)), '{}')
		FROM collection_entries e WHERE $1::bigint = 0 OR e.collection_id = $1 ORDER BY e.id`, id)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var e catalog.CollectionEntry
		var coll int64
		if err := rows.Scan(&e.ID, &coll, &e.Kind, &e.TMDbID, &e.TitleID, &e.Name, &e.Year, &e.ReleaseDate,
			&e.PosterURL, &e.Overview, &e.AddedAt, &e.Titles); err != nil {
			rows.Close()
			return nil, err
		}
		if i, ok := at[coll]; ok {
			cs[i].Entries = append(cs[i].Entries, e)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	rows, err = d.Pool.Query(ctx, `
		SELECT o.id, o.collection_id, o.name, COALESCE(i.entry_id, 0), COALESCE(i.section, ''), i.position IS NOT NULL
		FROM collection_orders o LEFT JOIN collection_order_items i ON i.order_id = o.id
		WHERE $1::bigint = 0 OR o.collection_id = $1 ORDER BY o.created_at, o.id, i.position`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var oid, coll, entry int64
		var name, section string
		var item bool
		if err := rows.Scan(&oid, &coll, &name, &entry, &section, &item); err != nil {
			return nil, err
		}
		i, ok := at[coll]
		if !ok {
			continue
		}
		os := cs[i].Orders
		if len(os) == 0 || os[len(os)-1].ID != oid {
			os = append(os, catalog.CollectionOrder{ID: oid, Name: name, Items: []catalog.OrderItem{}})
		}
		if item {
			os[len(os)-1].Items = append(os[len(os)-1].Items, catalog.OrderItem{EntryID: entry, Section: section})
		}
		cs[i].Orders = os
	}
	return cs, rows.Err()
}

// Collection loads one collection.
func (d *DB) Collection(ctx context.Context, id int64) (catalog.Collection, error) {
	if id <= 0 {
		return catalog.Collection{}, catalog.ErrNotFound
	}
	cs, err := d.Collections(ctx, id)
	if err != nil {
		return catalog.Collection{}, err
	}
	if len(cs) == 0 {
		return catalog.Collection{}, catalog.ErrNotFound
	}
	return cs[0], nil
}

// CreateCollection makes a collection by hand, with the given titles in it.
func (d *DB) CreateCollection(ctx context.Context, name, description string, titleIDs []int64) (int64, error) {
	var id int64
	err := pgx.BeginFunc(ctx, d.Pool, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `INSERT INTO collections (name, description) VALUES ($1, $2) RETURNING id`,
			name, description).Scan(&id); err != nil {
			return err
		}
		return addEntries(ctx, tx, id, titleIDs)
	})
	return id, err
}

// sqlAddEntries adds titles to a collection: by TMDb ID when they have one
// (so any copy of it counts), else the title itself. Only movies and shows.
const sqlAddEntries = `
	INSERT INTO collection_entries (collection_id, kind, tmdb_id, title_id, name, year, release_date, poster_url, overview)
	SELECT $1, t.media_type, t.tmdb_id, CASE WHEN t.tmdb_id IS NULL THEN t.id END, t.name, t.year,
	       t.release_date, '', COALESCE(t.overview, '')
	FROM titles t WHERE t.id = ANY($2::bigint[]) AND t.media_type IN ('movie', 'tv')
	ON CONFLICT DO NOTHING`

func addEntries(ctx context.Context, tx pgx.Tx, collectionID int64, titleIDs []int64) error {
	if len(titleIDs) == 0 {
		return nil
	}
	// Added by hand: no longer "taken out".
	if _, err := tx.Exec(ctx, `
		DELETE FROM collection_removed r USING titles t
		WHERE r.collection_id = $1 AND t.id = ANY($2::bigint[]) AND r.kind = t.media_type AND r.tmdb_id = t.tmdb_id`,
		collectionID, titleIDs); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, sqlAddEntries, collectionID, titleIDs)
	return err
}

// AddToCollection adds titles (movies and shows) to a collection.
func (d *DB) AddToCollection(ctx context.Context, collectionID int64, titleIDs []int64) error {
	return pgx.BeginFunc(ctx, d.Pool, func(tx pgx.Tx) error {
		var ok bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM collections WHERE id = $1)`, collectionID).Scan(&ok); err != nil {
			return err
		}
		if !ok {
			return catalog.ErrNotFound
		}
		return addEntries(ctx, tx, collectionID, titleIDs)
	})
}

// RemoveFromCollection takes an entry out of a collection (and its
// orders), remembering it so collections from TMDb don't put it back.
func (d *DB) RemoveFromCollection(ctx context.Context, collectionID, entryID int64) error {
	return pgx.BeginFunc(ctx, d.Pool, func(tx pgx.Tx) error {
		var kind string
		var tmdb *int
		err := tx.QueryRow(ctx, `DELETE FROM collection_entries WHERE id = $1 AND collection_id = $2 RETURNING kind, tmdb_id`,
			entryID, collectionID).Scan(&kind, &tmdb)
		if errors.Is(err, pgx.ErrNoRows) {
			return catalog.ErrNotFound
		}
		if err != nil || tmdb == nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO collection_removed VALUES ($1, $2, $3) ON CONFLICT DO NOTHING`, collectionID, kind, *tmdb)
		return err
	})
}

// EditCollection changes a collection's name, description, display or
// default order (checked by the caller).
func (d *DB) EditCollection(ctx context.Context, id int64, e catalog.CollectionEdit) error {
	tag, err := d.Pool.Exec(ctx, `
		UPDATE collections SET name = COALESCE($2, name), description = COALESCE($3, description),
		       display = COALESCE($4, display), default_order = COALESCE($5, default_order)
		WHERE id = $1`, id, e.Name, e.Description, e.Display, e.DefaultOrder)
	if err == nil && tag.RowsAffected() == 0 {
		err = catalog.ErrNotFound
	}
	return err
}

// DeleteCollection deletes a collection, its orders and placeholders, never
// any media. One made from TMDb isn't made again.
func (d *DB) DeleteCollection(ctx context.Context, id int64) error {
	return pgx.BeginFunc(ctx, d.Pool, func(tx pgx.Tx) error {
		var tmdb *int
		if err := tx.QueryRow(ctx, `DELETE FROM collections WHERE id = $1 RETURNING tmdb_collection_id`, id).Scan(&tmdb); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return catalog.ErrNotFound
			}
			return err
		}
		if tmdb != nil {
			_, err := tx.Exec(ctx, `INSERT INTO collections_dismissed VALUES ($1) ON CONFLICT DO NOTHING`, *tmdb)
			return err
		}
		return nil
	})
}

// SaveCollectionOrder makes a custom order (orderID 0) or replaces one's
// name and items (checked by the caller with Collection.CheckOrderItems).
// It returns the order's ID.
func (d *DB) SaveCollectionOrder(ctx context.Context, collectionID, orderID int64, name string, items []catalog.OrderItem) (int64, error) {
	err := pgx.BeginFunc(ctx, d.Pool, func(tx pgx.Tx) error {
		if orderID == 0 {
			if err := tx.QueryRow(ctx, `INSERT INTO collection_orders (collection_id, name) VALUES ($1, $2) RETURNING id`,
				collectionID, name).Scan(&orderID); err != nil {
				return err
			}
		} else {
			tag, err := tx.Exec(ctx, `UPDATE collection_orders SET name = $3 WHERE id = $2 AND collection_id = $1`, collectionID, orderID, name)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				return catalog.ErrNotFound
			}
			if _, err := tx.Exec(ctx, `DELETE FROM collection_order_items WHERE order_id = $1`, orderID); err != nil {
				return err
			}
		}
		entries := make([]*int64, len(items))
		sections := make([]*string, len(items))
		for i, it := range items {
			if it.EntryID != 0 {
				entries[i] = &it.EntryID
			} else {
				s := strings.TrimSpace(it.Section)
				sections[i] = &s
			}
		}
		_, err := tx.Exec(ctx, `
			INSERT INTO collection_order_items (order_id, position, entry_id, section)
			SELECT $1, n, e, s FROM unnest($2::bigint[], $3::text[]) WITH ORDINALITY AS x(e, s, n)`, orderID, entries, sections)
		return err
	})
	return orderID, err
}

// DeleteCollectionOrder deletes a custom order; a collection whose default
// it was goes back to release order, as do people who chose it.
func (d *DB) DeleteCollectionOrder(ctx context.Context, collectionID, orderID int64) error {
	return pgx.BeginFunc(ctx, d.Pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `DELETE FROM collection_orders WHERE id = $1 AND collection_id = $2`, orderID, collectionID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return catalog.ErrNotFound
		}
		gone := catalog.CustomOrder(orderID)
		if _, err := tx.Exec(ctx, `UPDATE collections SET default_order = 'release' WHERE id = $1 AND default_order = $2`, collectionID, gone); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `DELETE FROM collection_choices WHERE collection_id = $1 AND chosen = $2`, collectionID, gone)
		return err
	})
}

// ChosenOrders is the person's (catalog.Person) chosen order per collection.
func (d *DB) ChosenOrders(ctx context.Context) (map[int64]string, error) {
	rows, err := d.Pool.Query(ctx, `SELECT collection_id, chosen FROM collection_choices WHERE user_id IS NOT DISTINCT FROM $1::bigint`,
		catalog.Person(ctx))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]string{}
	for rows.Next() {
		var id int64
		var o string
		if err := rows.Scan(&id, &o); err != nil {
			return nil, err
		}
		out[id] = o
	}
	return out, rows.Err()
}

// ChooseOrder remembers the order the person chose for a collection.
func (d *DB) ChooseOrder(ctx context.Context, collectionID int64, order string) error {
	_, err := d.Pool.Exec(ctx, `
		INSERT INTO collection_choices (user_id, collection_id, chosen) VALUES ($1, $2, $3)
		ON CONFLICT (COALESCE(user_id, 0), collection_id) DO UPDATE SET chosen = EXCLUDED.chosen`,
		catalog.Person(ctx), collectionID, order)
	return err
}

// AutoCollectionsDue lists the TMDb collections the server's movies belong
// to, other than ones an admin deleted.
func (d *DB) AutoCollectionsDue(ctx context.Context) ([]catalog.AutoCollection, error) {
	rows, err := d.Pool.Query(ctx, `
		SELECT t.collection_tmdb_id, max(t.collection_name), COALESCE(max(c.fetched_at), 'epoch')
		FROM titles t LEFT JOIN collections c ON c.tmdb_collection_id = t.collection_tmdb_id
		WHERE t.media_type = 'movie' AND t.collection_tmdb_id IS NOT NULL AND `+notPrivate+`
		  AND NOT EXISTS (SELECT 1 FROM collections_dismissed x WHERE x.tmdb_collection_id = t.collection_tmdb_id)
		GROUP BY t.collection_tmdb_id ORDER BY t.collection_tmdb_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []catalog.AutoCollection
	for rows.Next() {
		var a catalog.AutoCollection
		if err := rows.Scan(&a.TMDbID, &a.Name, &a.Fetched); err != nil {
			return nil, err
		}
		if a.Fetched.Year() < 2000 {
			a.Fetched = time.Time{}
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// SaveAutoCollection makes or updates the collection for a TMDb collection:
// the server's movies in it, and when parts is not nil (TMDb was read) every
// film TMDb lists, as placeholders until a library has them. The name is
// set only when the collection is made, so an admin's rename stays.
func (d *DB) SaveAutoCollection(ctx context.Context, a catalog.AutoCollection, overview, poster, backdrop string, parts []catalog.CollectionPart) error {
	return pgx.BeginFunc(ctx, d.Pool, func(tx pgx.Tx) error {
		var id int64
		err := tx.QueryRow(ctx, `
			INSERT INTO collections (name, description, tmdb_collection_id, poster_url, backdrop_url)
			VALUES ($1, $2, $3, $4, $5)
			ON CONFLICT (tmdb_collection_id) DO UPDATE SET
			    description = CASE WHEN collections.description = '' THEN EXCLUDED.description ELSE collections.description END,
			    poster_url = CASE WHEN EXCLUDED.poster_url <> '' THEN EXCLUDED.poster_url ELSE collections.poster_url END,
			    backdrop_url = CASE WHEN EXCLUDED.backdrop_url <> '' THEN EXCLUDED.backdrop_url ELSE collections.backdrop_url END
			RETURNING id`, a.Name, overview, a.TMDbID, poster, backdrop).Scan(&id)
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23514" { // an empty name
			return nil
		}
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO collection_entries (collection_id, kind, tmdb_id, name, year, release_date, overview)
			SELECT DISTINCT ON (t.tmdb_id) $1::bigint, 'movie', t.tmdb_id, t.name, t.year,
			       t.release_date, COALESCE(t.overview, '')
			FROM titles t WHERE t.media_type = 'movie' AND t.collection_tmdb_id = $2 AND t.tmdb_id IS NOT NULL AND `+notPrivate+`
			  AND NOT EXISTS (SELECT 1 FROM collection_removed r WHERE r.collection_id = $1 AND r.kind = 'movie' AND r.tmdb_id = t.tmdb_id)
			ORDER BY t.tmdb_id, t.id
			ON CONFLICT DO NOTHING`, id, a.TMDbID); err != nil {
			return err
		}
		if parts == nil {
			return nil
		}
		for _, p := range parts {
			var gone bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM collection_removed WHERE collection_id = $1 AND kind = 'movie' AND tmdb_id = $2)`,
				id, p.TMDbID).Scan(&gone); err != nil {
				return err
			}
			if gone {
				continue
			}
			var year *int
			var date *string
			if len(p.ReleaseDate) == 10 {
				y := 0
				for _, c := range p.ReleaseDate[:4] {
					y = y*10 + int(c-'0')
				}
				year, date = &y, &p.ReleaseDate
			}
			if _, err := tx.Exec(ctx, `
				INSERT INTO collection_entries (collection_id, kind, tmdb_id, name, year, release_date, poster_url, overview)
				VALUES ($1, 'movie', $2, $3, $4, $5::date, $6, $7)
				ON CONFLICT (collection_id, kind, tmdb_id) WHERE tmdb_id IS NOT NULL DO UPDATE SET
				    name = EXCLUDED.name, year = COALESCE(EXCLUDED.year, collection_entries.year),
				    release_date = COALESCE(EXCLUDED.release_date, collection_entries.release_date),
				    poster_url = CASE WHEN EXCLUDED.poster_url <> '' THEN EXCLUDED.poster_url ELSE collection_entries.poster_url END,
				    overview = CASE WHEN EXCLUDED.overview <> '' THEN EXCLUDED.overview ELSE collection_entries.overview END`,
				id, p.TMDbID, p.Name, year, date, p.PosterURL, p.Overview); err != nil {
				return err
			}
		}
		_, err = tx.Exec(ctx, `UPDATE collections SET fetched_at = now() WHERE id = $1`, id)
		return err
	})
}
