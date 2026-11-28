package db

import (
	"context"
	"errors"
	"strconv"

	"github.com/jackc/pgx/v5"

	"github.com/JustinTDCT/CineVault/internal/catalog"
)

// Artwork a person chose in the Edit dialog. kind is "poster" or
// "background"; the lock field is poster or backdrop.

func artColumn(kind string) (col, field string, ok bool) {
	switch kind {
	case "poster":
		return "poster_override", catalog.FieldPoster, true
	case "background":
		return "backdrop_override", catalog.FieldBackdrop, true
	}
	return "", "", false
}

// ErrBadArtKind: the kind isn't poster or background.
var ErrBadArtKind = errors.New("art kind must be poster or background")

// SetTitleArt makes url the title's poster or background and locks it.
// Uploaded images of that kind it no longer uses are deleted.
func (d *DB) SetTitleArt(ctx context.Context, id int64, kind, url string) error {
	col, field, ok := artColumn(kind)
	if !ok {
		return ErrBadArtKind
	}
	tx, err := d.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	tag, err := tx.Exec(ctx, `UPDATE titles SET `+col+` = $2,
		locked_fields = ARRAY(SELECT DISTINCT unnest(locked_fields || ARRAY[$3::text]) ORDER BY 1), updated_at = now()
		WHERE id = $1`, id, url, field)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return catalog.ErrNotFound
	}
	if _, err := tx.Exec(ctx, `DELETE FROM title_art WHERE title_id = $1 AND kind = $2 AND '/api/art/' || id <> $3`, id, kind, url); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// ClearTitleArt goes back to the automatic poster or background, unlocks
// it, and deletes an uploaded image.
func (d *DB) ClearTitleArt(ctx context.Context, id int64, kind string) error {
	col, field, ok := artColumn(kind)
	if !ok {
		return ErrBadArtKind
	}
	tx, err := d.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	tag, err := tx.Exec(ctx, `UPDATE titles SET `+col+` = NULL, locked_fields = array_remove(locked_fields, $2), updated_at = now()
		WHERE id = $1`, id, field)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return catalog.ErrNotFound
	}
	if _, err := tx.Exec(ctx, `DELETE FROM title_art WHERE title_id = $1 AND kind = $2`, id, kind); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// SaveTitleArt stores an uploaded image and makes it the title's poster or
// background; it returns the image's URL (/api/art/{id}).
func (d *DB) SaveTitleArt(ctx context.Context, id int64, kind, contentType string, data []byte) (string, error) {
	if _, _, ok := artColumn(kind); !ok {
		return "", ErrBadArtKind
	}
	var artID int64
	err := d.Pool.QueryRow(ctx, `INSERT INTO title_art (title_id, kind, content_type, data) VALUES ($1, $2, $3, $4) RETURNING id`,
		id, kind, contentType, data).Scan(&artID)
	var fk interface{ SQLState() string }
	if errors.As(err, &fk) && fk.SQLState() == "23503" {
		return "", catalog.ErrNotFound
	}
	if err != nil {
		return "", err
	}
	url := "/api/art/" + strconv.FormatInt(artID, 10)
	return url, d.SetTitleArt(ctx, id, kind, url)
}

// TitleArt returns an uploaded image, or catalog.ErrNotFound.
func (d *DB) TitleArt(ctx context.Context, artID int64) (contentType string, data []byte, err error) {
	err = d.Pool.QueryRow(ctx, `SELECT content_type, data FROM title_art WHERE id = $1`, artID).Scan(&contentType, &data)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil, catalog.ErrNotFound
	}
	return contentType, data, err
}
