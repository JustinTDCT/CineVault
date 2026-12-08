package db

import (
	"context"

	"github.com/JustinTDCT/CineVault/internal/match"
	"github.com/jackc/pgx/v5"
)

func (d *DB) fillItems(ctx context.Context, sql string, limit int) ([]match.FillItem, error) {
	rows, err := d.Pool.Query(ctx, sql, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (match.FillItem, error) {
		var it match.FillItem
		err := r.Scan(&it.TitleID, &it.MBID)
		return it, err
	})
}

// MusicVideosToFill implements match.FillStore.
func (d *DB) MusicVideosToFill(ctx context.Context, limit int) ([]match.FillItem, error) {
	return d.fillItems(ctx, `SELECT id, mb_recording_id FROM titles
		WHERE media_type = 'musicvideo' AND COALESCE(mb_recording_id, '') <> '' AND filled_at IS NULL
		ORDER BY id LIMIT $1`, limit)
}

// AlbumDatesToFill implements match.FillStore.
func (d *DB) AlbumDatesToFill(ctx context.Context, limit int) ([]match.FillItem, error) {
	return d.fillItems(ctx, `SELECT id, mb_release_group_id FROM titles
		WHERE media_type = 'music' AND COALESCE(mb_release_group_id, '') <> '' AND release_date IS NULL AND filled_at IS NULL
		ORDER BY id LIMIT $1`, limit)
}

var sqlFillGenres = automaticUpdate([]set{
	{"genres", "genres", "CASE WHEN cardinality($2::text[]) > 0 THEN $2::text[] ELSE t.genres END"},
}, "filled_at = now()")

var sqlFillDate = automaticUpdate([]set{
	{"release_date", "release_date", "COALESCE(NULLIF($2::text, '')::date, t.release_date)"},
}, "filled_at = now()")

// SaveFilledGenres implements match.FillStore.
func (d *DB) SaveFilledGenres(ctx context.Context, titleID int64, genres []string) error {
	if genres == nil {
		genres = []string{}
	}
	_, err := d.Pool.Exec(ctx, sqlFillGenres, titleID, genres)
	return err
}

// SaveFilledDate implements match.FillStore.
func (d *DB) SaveFilledDate(ctx context.Context, titleID int64, date string) error {
	_, err := d.Pool.Exec(ctx, sqlFillDate, titleID, date)
	return err
}
