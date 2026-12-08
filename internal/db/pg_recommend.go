package db

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/JustinTDCT/CineVault/internal/catalog"
	"github.com/jackc/pgx/v5"
)

// A library's Recommended rows (Library recommendations spec). Each query
// is one library's titles the person may see, for the person asking
// (catalog.Person), at most limit. seed varies the picks (a day and a
// person), so rows like "Top in Comedy" change from day to day but not on
// every page load.

// RecLayout is a library's saved rows: the person's own (user set), or the
// admin's default (user nil); nil when none is saved.
func (d *DB) RecLayout(ctx context.Context, libraryID int64, user *int64) (*catalog.RecLayout, error) {
	var raw []byte
	err := d.Pool.QueryRow(ctx, `SELECT rows FROM library_rows WHERE library_id = $1 AND user_id IS NOT DISTINCT FROM $2::bigint`,
		libraryID, user).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var l catalog.RecLayout
	if err := json.Unmarshal(raw, &l); err != nil {
		return nil, err
	}
	return &l, nil
}

// SetRecLayout saves a library's rows (user nil: the default); nil l
// removes them.
func (d *DB) SetRecLayout(ctx context.Context, libraryID int64, user *int64, l *catalog.RecLayout) error {
	if _, err := d.Pool.Exec(ctx, `DELETE FROM library_rows WHERE library_id = $1 AND user_id IS NOT DISTINCT FROM $2::bigint`, libraryID, user); err != nil {
		return err
	}
	if l == nil {
		return nil
	}
	raw, err := json.Marshal(l)
	if err != nil {
		return err
	}
	_, err = d.Pool.Exec(ctx, `INSERT INTO library_rows (library_id, user_id, rows) VALUES ($1, $2, $3)`, libraryID, user, raw)
	return err
}

// recWatchedBy is "the person watched (or finished) title t", a title or
// any of its episodes.
const recWatchedBy = `EXISTS (SELECT 1 FROM watched w WHERE w.title_id = t.id AND w.user_id IS NOT DISTINCT FROM $2::bigint)`

// recOrders are the simple rows: a FROM/WHERE addition and an order.
var recOrders = map[string]struct{ join, where, order string }{
	catalog.RecRecent: {`JOIN LATERAL (SELECT max(v.added_at) AS added FROM versions v JOIN editions e ON e.id = v.edition_id
		WHERE e.title_id = t.id AND v.missing_since IS NULL) a ON a.added IS NOT NULL`, "true", `a.added DESC, t.id DESC`},
	catalog.RecNewShows:  {"", "true", `t.created_at DESC, t.id DESC`},
	catalog.RecUnwatched: {"", "NOT " + recWatchedBy, `t.rating DESC NULLS LAST, t.year DESC NULLS LAST, t.id DESC`},
	catalog.RecWatched: {`JOIN LATERAL (SELECT max(w.watched_at) AS at FROM watched w WHERE w.title_id = t.id
		AND w.user_id IS NOT DISTINCT FROM $2::bigint) w ON w.at IS NOT NULL`, "true", `w.at DESC, t.id DESC`},
	catalog.RecPlayed: {`JOIN LATERAL (SELECT max(p.started_at) AS at FROM plays p WHERE p.title_id = t.id
		AND p.user_id IS NOT DISTINCT FROM $2::bigint) p ON p.at IS NOT NULL`, "true", `p.at DESC, t.id DESC`},
	catalog.RecMost: {`JOIN LATERAL (SELECT count(*) AS n FROM plays p WHERE p.title_id = t.id
		AND p.user_id IS NOT DISTINCT FROM $2::bigint) p ON p.n > 0`, "true", `p.n DESC, t.id DESC`},
}

// RecTitles is one of the simple rows (RecReleased, RecRecent,
// RecNewShows, RecUnwatched, RecWatched, RecPlayed, RecMost), RecContinue
// or RecSeries.
func (d *DB) RecTitles(ctx context.Context, libraryID int64, row string, limit int, f catalog.TitleFilter) ([]catalog.Title, error) {
	args := []any{libraryID, catalog.Person(ctx), limit}
	var sql string
	switch row {
	case catalog.RecContinue:
		args[2] = limit * 4 // some turn out finished
		sql = `SELECT pp.title_id FROM playback_progress pp JOIN titles t ON t.id = pp.title_id
			WHERE t.library_id = $1 AND pp.user_id IS NOT DISTINCT FROM $2::bigint AND NOT pp.off_continue AND ` + filtered(f, &args) + `
			ORDER BY pp.updated_at DESC, pp.title_id DESC LIMIT $3`
	case catalog.RecSeries:
		// The first unfinished book of each series with an earlier one
		// finished, the series read most recently first.
		sql = `SELECT id FROM (
			SELECT DISTINCT ON (t.series) t.id,
			       (SELECT max(w.watched_at) FROM titles t2 JOIN watched w ON w.title_id = t2.id AND w.user_id IS NOT DISTINCT FROM $2::bigint
			        WHERE t2.library_id = t.library_id AND t2.series = t.series) AS last
			FROM titles t
			WHERE t.library_id = $1 AND t.series IS NOT NULL AND t.series_index IS NOT NULL AND NOT ` + recWatchedBy + `
			  AND EXISTS (SELECT 1 FROM titles t2 JOIN watched w ON w.title_id = t2.id AND w.user_id IS NOT DISTINCT FROM $2::bigint
			              WHERE t2.library_id = t.library_id AND t2.series = t.series AND t2.series_index < t.series_index)
			  AND ` + filtered(f, &args) + `
			ORDER BY t.series, t.series_index) x
			ORDER BY last DESC NULLS LAST, id LIMIT $3`
	default:
		o, ok := recOrders[row]
		if !ok {
			return nil, fmt.Errorf("unknown row %q", row)
		}
		// $2 (the person) is typed even in rows that don't use it.
		sql = `SELECT t.id FROM titles t ` + o.join + `
			WHERE t.library_id = $1 AND ($2::bigint IS NULL OR true) AND ` + o.where + ` AND ` + filtered(f, &args) + `
			ORDER BY ` + o.order + ` LIMIT $3`
	}
	ids, err := d.ids(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	ts, err := d.titlesInOrder(ctx, ids)
	if err != nil || row != catalog.RecContinue {
		return ts, err
	}
	out := make([]catalog.Title, 0, limit)
	for _, t := range ts {
		if catalog.InProgress(t) && len(out) < limit {
			out = append(out, t)
		}
	}
	return out, nil
}

// RecReleased is "Recently released": titles released in the last days
// days, newest first. Only a release date counts: a year alone says
// nothing about the last few weeks.
//
// A TV library's is "Recently aired": shows with an episode you have that
// aired in the window, the latest such episode first.
func (d *DB) RecReleased(ctx context.Context, libraryID int64, kind string, days, limit int, f catalog.TitleFilter) ([]catalog.Title, error) {
	args := []any{libraryID, days, limit}
	if kind == "tv" {
		ids, err := d.ids(ctx, `SELECT t.id FROM titles t
			JOIN LATERAL (SELECT max(ep.air_date) AS aired FROM episodes ep
			              WHERE ep.title_id = t.id AND ep.air_date <= current_date AND ep.air_date > current_date - $2::int
			                AND EXISTS (SELECT 1 FROM versions v WHERE v.episode_id = ep.id AND v.missing_since IS NULL)) e ON e.aired IS NOT NULL
			WHERE t.library_id = $1 AND `+filtered(f, &args)+`
			ORDER BY e.aired DESC, t.id DESC LIMIT $3`, args...)
		if err != nil {
			return nil, err
		}
		return d.titlesInOrder(ctx, ids)
	}
	ids, err := d.ids(ctx, `SELECT t.id FROM titles t
		WHERE t.library_id = $1 AND t.release_date <= current_date AND t.release_date > current_date - $2::int AND `+filtered(f, &args)+`
		ORDER BY t.release_date DESC, t.id DESC LIMIT $3`, args...)
	if err != nil {
		return nil, err
	}
	return d.titlesInOrder(ctx, ids)
}

// RecBecause is "Because you watched": the title the person watched last
// in the library, and the unwatched titles most like it (shared genres,
// cast, directors and film series), best first. No seed: nothing.
func (d *DB) RecBecause(ctx context.Context, libraryID int64, limit int, f catalog.TitleFilter) (*catalog.Title, []catalog.Title, error) {
	args := []any{libraryID, catalog.Person(ctx)}
	seeds, err := d.ids(ctx, `SELECT t.id FROM titles t JOIN watched w ON w.title_id = t.id AND w.user_id IS NOT DISTINCT FROM $2::bigint
		WHERE t.library_id = $1 AND `+filtered(f, &args)+` ORDER BY w.watched_at DESC LIMIT 1`, args...)
	if err != nil || len(seeds) == 0 {
		return nil, nil, err
	}
	args = []any{libraryID, catalog.Person(ctx), limit, seeds[0]}
	ids, err := d.ids(ctx, `
		WITH s AS (
			SELECT genres, COALESCE(directors, '{}') AS directors, collection_tmdb_id AS coll,
			       ARRAY(SELECT c->>'name' FROM jsonb_array_elements(COALESCE(cast_members, '[]')) WITH ORDINALITY x(c, i) WHERE i <= 8) AS cast_names
			FROM titles WHERE id = $4)
		SELECT id FROM (
			SELECT t.id, t.rating,
			       2 * cardinality(ARRAY(SELECT unnest(t.genres) INTERSECT SELECT unnest(s.genres)))
			     + 3 * cardinality(ARRAY(SELECT unnest(COALESCE(t.directors, '{}')) INTERSECT SELECT unnest(s.directors)))
			     + 3 * (SELECT count(*) FROM jsonb_array_elements(COALESCE(t.cast_members, '[]')) WITH ORDINALITY x(c, i)
			            WHERE i <= 15 AND c->>'name' = ANY(s.cast_names))
			     + CASE WHEN t.collection_tmdb_id IS NOT NULL AND t.collection_tmdb_id = s.coll THEN 4 ELSE 0 END AS score
			FROM titles t, s
			WHERE t.library_id = $1 AND t.id <> $4 AND NOT `+recWatchedBy+` AND `+filtered(f, &args)+`) x
		WHERE score >= 3 ORDER BY score DESC, rating DESC NULLS LAST, id DESC LIMIT $3`, args...)
	if err != nil {
		return nil, nil, err
	}
	seed, err := d.titlesInOrder(ctx, seeds)
	if err != nil || len(seed) == 0 {
		return nil, nil, err
	}
	ts, err := d.titlesInOrder(ctx, ids)
	return &seed[0], ts, err
}

// RecPerson picks an actor (who "cast") in at least three of the library's
// titles, or a director ("director") of at least two, by seed, and returns
// their titles best rated first.
func (d *DB) RecPerson(ctx context.Context, libraryID int64, who, seed string, limit int, f catalog.TitleFilter) (string, []catalog.Title, error) {
	args := []any{libraryID, seed}
	names := `SELECT c->>'name' FROM jsonb_array_elements(COALESCE(t.cast_members, '[]')) WITH ORDINALITY x(c, i) WHERE i <= 5`
	least := 3
	if who == "director" {
		names, least = `SELECT unnest(COALESCE(t.directors, '{}'))`, 2
	}
	var name string
	err := d.Pool.QueryRow(ctx, `SELECT n FROM titles t, LATERAL (`+names+`) AS z(n)
		WHERE t.library_id = $1 AND n <> '' AND `+filtered(f, &args)+`
		GROUP BY n HAVING count(DISTINCT t.id) >= `+itoa(least)+` ORDER BY md5(n || $2) LIMIT 1`, args...).Scan(&name)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil, nil
	}
	if err != nil {
		return "", nil, err
	}
	args = []any{libraryID, name, limit}
	ids, err := d.ids(ctx, `SELECT t.id FROM titles t WHERE t.library_id = $1 AND $2 IN (`+names+`) AND `+filtered(f, &args)+`
		ORDER BY t.rating DESC NULLS LAST, t.year DESC NULLS LAST, t.id DESC LIMIT $3`, args...)
	if err != nil {
		return "", nil, err
	}
	ts, err := d.titlesInOrder(ctx, ids)
	return name, ts, err
}

// RecGenres picks n of the library's genres with at least four titles, by
// seed.
func (d *DB) RecGenres(ctx context.Context, libraryID int64, n int, seed string, f catalog.TitleFilter) ([]string, error) {
	args := []any{libraryID, seed, n}
	rows, err := d.Pool.Query(ctx, `SELECT g FROM titles t, unnest(t.genres) g WHERE t.library_id = $1 AND `+filtered(f, &args)+`
		GROUP BY g HAVING count(*) >= 4 ORDER BY md5(g || $2) LIMIT $3`, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// RecGenre is a genre's best rated titles (the rest by seed).
func (d *DB) RecGenre(ctx context.Context, libraryID int64, genre, seed string, limit int, f catalog.TitleFilter) ([]catalog.Title, error) {
	args := []any{libraryID, genre, limit, seed}
	ids, err := d.ids(ctx, `SELECT t.id FROM titles t WHERE t.library_id = $1 AND $2 = ANY(t.genres) AND `+filtered(f, &args)+`
		ORDER BY t.rating DESC NULLS LAST, md5(t.id::text || $4) LIMIT $3`, args...)
	if err != nil {
		return nil, err
	}
	return d.titlesInOrder(ctx, ids)
}

// RecArtists are the artists the person plays most in a music library,
// each with their most played album.
func (d *DB) RecArtists(ctx context.Context, libraryID int64, limit int, f catalog.TitleFilter) ([]catalog.RecArtist, error) {
	args := []any{libraryID, catalog.Person(ctx), limit}
	rows, err := d.Pool.Query(ctx, `
		SELECT t.artist, sum(p.n)::int, (array_agg(t.id ORDER BY p.n DESC, t.id))[1]
		FROM titles t JOIN LATERAL (SELECT count(*) AS n FROM plays p WHERE p.title_id = t.id
		                            AND p.user_id IS NOT DISTINCT FROM $2::bigint) p ON p.n > 0
		WHERE t.library_id = $1 AND COALESCE(t.artist, '') <> '' AND `+filtered(f, &args)+`
		GROUP BY t.artist ORDER BY sum(p.n) DESC, t.artist LIMIT $3`, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (catalog.RecArtist, error) {
		var a catalog.RecArtist
		err := r.Scan(&a.Name, &a.Plays, &a.TitleID)
		return a, err
	})
}

// RecPictures are a Pictures library's rows: RecThisDay (taken on today's
// date in an earlier year), RecRecent, or one place (place, country).
func (d *DB) RecPictures(ctx context.Context, libraryID int64, row, place, country string, limit int, f catalog.TitleFilter) ([]catalog.Picture, error) {
	args := []any{libraryID}
	cte := fmt.Sprintf(picturesCTE, `t.library_id = $1 AND t.media_type = 'picture' AND `+filtered(f, &args))
	switch row {
	case catalog.RecThisDay:
		return d.queryPictures(ctx, cte, args, `taken IS NOT NULL AND precision IN ('time', 'day')
			AND to_char(taken, 'MM-DD') = to_char(current_date, 'MM-DD') AND taken < date_trunc('year', current_date)`,
			"taken DESC, title_id DESC", 0, limit, "taken")
	case catalog.RecRecent:
		return d.queryPictures(ctx, cte, args, "true", "vid DESC", 0, limit, "taken")
	case catalog.RecPlaces:
		args = append(args, place, country)
		return d.queryPictures(ctx, cte, args, `place = $`+itoa(len(args)-1)+` AND COALESCE(country, '') = $`+itoa(len(args)),
			"taken DESC NULLS LAST, title_id DESC", 0, limit, "taken")
	}
	return nil, fmt.Errorf("unknown row %q", row)
}

// RecPlaces picks n places with at least three pictures, by seed: the
// town's name and its country.
func (d *DB) RecPlaces(ctx context.Context, libraryID int64, n int, seed string, f catalog.TitleFilter) ([][2]string, error) {
	args := []any{libraryID}
	cte := fmt.Sprintf(picturesCTE, `t.library_id = $1 AND t.media_type = 'picture' AND `+filtered(f, &args))
	args = append(args, seed, n)
	rows, err := d.Pool.Query(ctx, cte+` SELECT place, COALESCE(country, '') FROM pics WHERE COALESCE(place, '') <> ''
		GROUP BY place, COALESCE(country, '') HAVING count(*) >= 3
		ORDER BY md5(place || $`+itoa(len(args)-1)+`) LIMIT $`+itoa(len(args)), args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) ([2]string, error) {
		var p [2]string
		err := r.Scan(&p[0], &p[1])
		return p, err
	})
}
