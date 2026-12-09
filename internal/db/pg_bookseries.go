package db

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/JustinTDCT/CineVault/internal/catalog"
)

// Books and audiobooks (Book series spec): series and authors, matched
// ignoring case.

// BookSeriesList is a library's series the person may see, A–Z, each with
// its most common spelling and author, how many books, the highest
// number, and its first book.
func (d *DB) BookSeriesList(ctx context.Context, libraryID int64, f catalog.TitleFilter) ([]catalog.BookSeries, error) {
	args := []any{libraryID}
	rows, err := d.Pool.Query(ctx, `
		SELECT mode() WITHIN GROUP (ORDER BY t.series), COALESCE(mode() WITHIN GROUP (ORDER BY t.artist), ''), count(*),
		       COALESCE(max(t.series_index), 0)::float8,
		       (array_agg(t.id ORDER BY t.series_index NULLS LAST, t.year NULLS LAST, t.sort_name, t.id))[1]
		FROM titles t
		WHERE t.library_id = $1 AND NULLIF(btrim(t.series), '') IS NOT NULL AND `+filtered(f, &args)+`
		GROUP BY lower(btrim(t.series))
		ORDER BY lower(btrim(mode() WITHIN GROUP (ORDER BY t.series)))`, args...)
	if err != nil {
		return nil, err
	}
	type row struct {
		s     catalog.BookSeries
		first int64
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (row, error) {
		var x row
		err := r.Scan(&x.s.Name, &x.s.Author, &x.s.Count, &x.s.Highest, &x.first)
		return x, err
	})
	if err != nil {
		return nil, err
	}
	ids := make([]int64, len(list))
	for i, x := range list {
		ids[i] = x.first
	}
	firsts, err := d.titlesInOrder(ctx, ids)
	if err != nil {
		return nil, err
	}
	byID := map[int64]*catalog.Title{}
	for i := range firsts {
		byID[firsts[i].ID] = &firsts[i]
	}
	out := make([]catalog.BookSeries, 0, len(list))
	for _, x := range list {
		x.s.First = byID[x.first]
		out = append(out, x.s)
	}
	return out, nil
}

// SeriesBooks are one series' books the person may see, in order (books
// with no number after, by year).
func (d *DB) SeriesBooks(ctx context.Context, libraryID int64, name string, f catalog.TitleFilter) ([]catalog.Title, error) {
	args := []any{libraryID, name}
	ids, err := d.ids(ctx, `SELECT t.id FROM titles t
		WHERE t.library_id = $1 AND lower(btrim(t.series)) = lower(btrim($2)) AND `+filtered(f, &args)+`
		ORDER BY t.series_index NULLS LAST, t.year NULLS LAST, t.sort_name, t.id`, args...)
	if err != nil {
		return nil, err
	}
	return d.titlesInOrder(ctx, ids)
}

// AuthorBooks are an author's books the person may see: those in a series
// first, by series and number, then the rest, newest first.
func (d *DB) AuthorBooks(ctx context.Context, libraryID int64, name string, f catalog.TitleFilter) ([]catalog.Title, error) {
	args := []any{libraryID, name}
	ids, err := d.ids(ctx, `SELECT t.id FROM titles t
		WHERE t.library_id = $1 AND lower(btrim(t.artist)) = lower(btrim($2)) AND `+filtered(f, &args)+`
		ORDER BY NULLIF(btrim(t.series), '') IS NULL, lower(btrim(t.series)), t.series_index NULLS LAST,
		         t.year DESC NULLS LAST, t.sort_name, t.id`, args...)
	if err != nil {
		return nil, err
	}
	return d.titlesInOrder(ctx, ids)
}

// RecAuthorBooks is "More by authors you read": books by authors the
// person has finished or started a book by, that they haven't started
// themselves; the authors read most recently first.
func (d *DB) RecAuthorBooks(ctx context.Context, libraryID int64, limit int, f catalog.TitleFilter) ([]catalog.Title, error) {
	args := []any{libraryID, catalog.Person(ctx), limit}
	ids, err := d.ids(ctx, `
		WITH read AS (
			SELECT lower(btrim(t.artist)) AS author, max(x.at) AS last FROM titles t
			JOIN (SELECT w.title_id, w.watched_at AS at FROM watched w WHERE w.user_id IS NOT DISTINCT FROM $2::bigint
			      UNION ALL
			      SELECT pp.title_id, pp.updated_at FROM playback_progress pp WHERE pp.user_id IS NOT DISTINCT FROM $2::bigint) x ON x.title_id = t.id
			WHERE t.library_id = $1 AND NULLIF(btrim(t.artist), '') IS NOT NULL
			GROUP BY 1)
		SELECT t.id FROM titles t JOIN read r ON r.author = lower(btrim(t.artist))
		WHERE t.library_id = $1
		  AND NOT EXISTS (SELECT 1 FROM watched w WHERE w.title_id = t.id AND w.user_id IS NOT DISTINCT FROM $2::bigint)
		  AND NOT EXISTS (SELECT 1 FROM playback_progress pp WHERE pp.title_id = t.id AND pp.user_id IS NOT DISTINCT FROM $2::bigint)
		  AND `+filtered(f, &args)+`
		ORDER BY r.last DESC, lower(btrim(t.series)) NULLS LAST, t.series_index NULLS LAST, t.year DESC NULLS LAST, t.id
		LIMIT $3`, args...)
	if err != nil {
		return nil, err
	}
	return d.titlesInOrder(ctx, ids)
}
