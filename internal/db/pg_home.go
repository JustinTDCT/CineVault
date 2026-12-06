package db

import (
	"context"
	"sort"
	"time"

	"github.com/JustinTDCT/CineVault/internal/catalog"
)

// titlesInOrder reads whole titles and returns them in the order of ids,
// leaving out any that went in between.
// TitlesInOrder loads titles by ID, in that order (missing ones left out).
func (d *DB) TitlesInOrder(ctx context.Context, ids []int64) ([]catalog.Title, error) {
	return d.titlesInOrder(ctx, ids)
}

func (d *DB) titlesInOrder(ctx context.Context, ids []int64) ([]catalog.Title, error) {
	if len(ids) == 0 {
		return []catalog.Title{}, nil
	}
	titles, err := d.queryTitles(ctx, sqlTitlesByID, ids, catalog.Person(ctx))
	if err != nil {
		return nil, err
	}
	byID := make(map[int64]catalog.Title, len(titles))
	for _, t := range titles {
		byID[t.ID] = t
	}
	out := make([]catalog.Title, 0, len(ids))
	for _, id := range ids {
		if t, ok := byID[id]; ok {
			out = append(out, t)
		}
	}
	return out, nil
}

func (d *DB) ids(ctx context.Context, sql string, args ...any) ([]int64, error) {
	rows, err := d.Pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// filtered appends the viewer's access filter to a query whose titles are t,
// with args already holding the query's own arguments.
// notPrivate leaves out titles of personal, adult and picture libraries, which
// stay out of shared places (Home's spotlight and Recently added); their
// own library rows and Continue still show them to whoever may see them.
const notPrivate = `NOT EXISTS (SELECT 1 FROM libraries pl WHERE pl.id = t.library_id AND pl.kind IN ('personal', 'adult_clip', 'adult_movie', 'picture'))`

// onHome keeps titles of libraries shown on Home (Spotlight, Continue,
// Recently added; its own row is left out in the server): each library's own choice, or its kind's default (private kinds
// off, as notPrivate).
const onHome = `EXISTS (SELECT 1 FROM libraries pl WHERE pl.id = t.library_id AND COALESCE(pl.on_home, pl.kind NOT IN ('personal', 'adult_clip', 'adult_movie', 'picture')))`

func filtered(f catalog.TitleFilter, args *[]any) string {
	a := accessWhere(f, func(v any) string {
		*args = append(*args, v)
		return "$" + itoa(len(*args))
	})
	if a == "" {
		return "true"
	}
	return a
}

// ContinueTitles returns titles started and not finished, most recently
// played first.
func (d *DB) ContinueTitles(ctx context.Context, limit int, f catalog.TitleFilter) ([]catalog.Title, error) {
	// More than needed, since some turn out finished.
	args := []any{limit * 6, catalog.Person(ctx)}
	ids, err := d.ids(ctx, `SELECT pp.title_id FROM playback_progress pp JOIN titles t ON t.id = pp.title_id
		WHERE pp.user_id IS NOT DISTINCT FROM $2::bigint AND NOT pp.off_continue AND `+filtered(f, &args)+` AND `+onHome+` ORDER BY pp.updated_at DESC, pp.title_id DESC LIMIT $1`, args...)
	if err != nil {
		return nil, err
	}
	ts, err := d.titlesInOrder(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make([]catalog.Title, 0, limit)
	for _, t := range ts {
		if catalog.InProgress(t) && len(out) < limit {
			out = append(out, t)
		}
	}
	return out, nil
}

// RecentTitles returns the titles whose newest file arrived most recently.
func (d *DB) RecentTitles(ctx context.Context, limit int, f catalog.TitleFilter) ([]catalog.Title, error) {
	args := []any{limit}
	ids, err := d.ids(ctx, `
		SELECT t.id FROM titles t
		JOIN LATERAL (SELECT max(v.added_at) AS added FROM versions v JOIN editions e ON e.id = v.edition_id
		              WHERE e.title_id = t.id AND v.missing_since IS NULL) a ON a.added IS NOT NULL
		WHERE `+filtered(f, &args)+` AND `+onHome+`
		ORDER BY a.added DESC, t.id DESC LIMIT $1`, args...)
	if err != nil {
		return nil, err
	}
	return d.titlesInOrder(ctx, ids)
}

// SpotlightTitles returns the movies and shows with a backdrop that score
// best today (catalog.SpotlightScore).
func (d *DB) SpotlightTitles(ctx context.Context, now time.Time, count int, f catalog.TitleFilter) ([]catalog.Title, error) {
	args := []any{catalog.Person(ctx)}
	where := filtered(f, &args)
	rows, err := d.Pool.Query(ctx, `
		SELECT t.id,
		       (SELECT count(*) FROM editions e WHERE e.title_id = t.id
		          AND (NOT e.from_cache OR EXISTS (SELECT 1 FROM versions v WHERE v.edition_id = e.id))),
		       (SELECT count(*) FROM editions e WHERE e.title_id = t.id AND e.from_cache
		          AND NOT EXISTS (SELECT 1 FROM versions v WHERE v.edition_id = e.id)),
		       COALESCE((SELECT max(v.added_at) FROM versions v JOIN editions e ON e.id = v.edition_id
		                  WHERE e.title_id = t.id AND v.missing_since IS NULL), t.created_at),
		       COALESCE(pp.position_seconds::float8 / NULLIF(pv.duration_seconds, 0)::float8 BETWEEN 0.02 AND 0.95, false)
		FROM titles t
		LEFT JOIN playback_progress pp ON pp.title_id = t.id AND pp.user_id IS NOT DISTINCT FROM $1::bigint
		LEFT JOIN versions pv ON pv.id = pp.version_id
		WHERE t.media_type IN ('movie', 'tv') AND `+onHome+` AND `+where+`
		  AND COALESCE(NULLIF(t.backdrop_override, ''), NULLIF(t.backdrop_path, '')) IS NOT NULL`, args...)
	if err != nil {
		return nil, err
	}
	var cs []catalog.SpotlightCandidate
	for rows.Next() {
		var c catalog.SpotlightCandidate
		if err := rows.Scan(&c.ID, &c.Owned, &c.Unowned, &c.AddedAt, &c.InProgress); err != nil {
			rows.Close()
			return nil, err
		}
		if c.Owned > 0 {
			cs = append(cs, c)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	sort.SliceStable(cs, func(i, j int) bool { return catalog.SpotlightScore(cs[i], now) > catalog.SpotlightScore(cs[j], now) })
	ids := make([]int64, 0, count)
	for _, c := range cs[:min(count, len(cs))] {
		ids = append(ids, c.ID)
	}
	return d.titlesInOrder(ctx, ids)
}

// LibraryCounts returns each library's number of titles and of titles with
// more than one edition on disk, for Home's library tiles.
func (d *DB) LibraryCounts(ctx context.Context, f catalog.TitleFilter) (map[int64]catalog.LibraryCount, error) {
	var args []any
	where := filtered(f, &args)
	rows, err := d.Pool.Query(ctx, `
		SELECT t.library_id, count(*),
		       count(*) FILTER (WHERE (SELECT count(DISTINCT e.id) FROM editions e JOIN versions v ON v.edition_id = e.id
		                               WHERE e.title_id = t.id AND v.missing_since IS NULL) > 1)
		FROM titles t WHERE `+where+` GROUP BY t.library_id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]catalog.LibraryCount{}
	for rows.Next() {
		var id int64
		var c catalog.LibraryCount
		if err := rows.Scan(&id, &c.Titles, &c.MultiEdition); err != nil {
			return nil, err
		}
		out[id] = c
	}
	return out, rows.Err()
}
