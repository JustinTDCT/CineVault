package db

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/JustinTDCT/CineVault/internal/match"
)

// Comic issues' release dates (migration 0056): from the issue's file,
// else Comic Vine (match.IssueDater).

// SetIssueDate implements scan.IssueDateStore: the file's date wins over
// Comic Vine's; a file that no longer says takes away only its own.
func (d *DB) SetIssueDate(ctx context.Context, trackID int64, released time.Time, precision string) error {
	if released.IsZero() {
		_, err := d.Pool.Exec(ctx, `UPDATE tracks SET release_date = NULL, release_precision = NULL, release_from = NULL
			WHERE id = $1 AND release_from = 'file'`, trackID)
		return err
	}
	_, err := d.Pool.Exec(ctx, `UPDATE tracks SET release_date = $2, release_precision = $3, release_from = 'file' WHERE id = $1`,
		trackID, released, precision)
	return err
}

// ComicSeriesToDate implements match.IssueDateStore.
func (d *DB) ComicSeriesToDate(ctx context.Context, limit int) ([]match.IssueDateSeries, error) {
	rows, err := d.Pool.Query(ctx, `
		SELECT t.id, t.comicvine_id FROM titles t
		WHERE t.media_type = 'comic' AND t.comicvine_id IS NOT NULL AND t.comicvine_id > 0
		  AND (t.issue_dates_volume IS DISTINCT FROM t.comicvine_id
		       OR EXISTS (SELECT 1 FROM tracks tr WHERE tr.title_id = t.id AND tr.release_date IS NULL AND tr.created_at > t.issue_dates_at))
		ORDER BY t.id LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (match.IssueDateSeries, error) {
		var s match.IssueDateSeries
		err := r.Scan(&s.TitleID, &s.VolumeID)
		return s, err
	})
}

// SaveIssueDates implements match.IssueDateStore: Comic Vine's dates for
// issues whose files give none (a different volume's dates go first).
func (d *DB) SaveIssueDates(ctx context.Context, s match.IssueDateSeries, issues []match.DatedIssue) error {
	tracks := make([]int32, len(issues))
	dates := make([]time.Time, len(issues))
	precisions := make([]string, len(issues))
	for i, x := range issues {
		tracks[i], dates[i], precisions[i] = int32(x.Track), x.Date, x.Precision
	}
	return pgx.BeginFunc(ctx, d.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE tracks SET release_date = NULL, release_precision = NULL, release_from = NULL
			WHERE title_id = $1 AND release_from = 'comicvine'`, s.TitleID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE tracks tr SET release_date = x.d, release_precision = x.p, release_from = 'comicvine'
			FROM (SELECT DISTINCT ON (n) n, d, p FROM unnest($2::int[], $3::date[], $4::text[]) AS u(n, d, p) ORDER BY n, d) x
			WHERE tr.title_id = $1 AND tr.track_number = x.n AND tr.track_number > 0 AND tr.release_from IS NULL`,
			s.TitleID, tracks, dates, precisions); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `UPDATE titles SET issue_dates_at = now(), issue_dates_volume = $2 WHERE id = $1`, s.TitleID, s.VolumeID)
		return err
	})
}
