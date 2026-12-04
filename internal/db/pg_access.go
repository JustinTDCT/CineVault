package db

import (
	"context"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/JustinTDCT/CineVault/internal/catalog"
)

// UserAccess returns what an account may see (accounts phase 2).
func (d *DB) UserAccess(ctx context.Context, userID int64) (catalog.UserAccess, error) {
	a := catalog.UserAccess{Levels: map[int64]string{}}
	err := d.Pool.QueryRow(ctx, `SELECT coalesce(age_limit, ''), coalesce(rating_region, ''), allow_unrated FROM users WHERE id = $1`,
		userID).Scan(&a.AgeLimit, &a.Region, &a.AllowUnrated)
	if errors.Is(err, pgx.ErrNoRows) {
		return a, catalog.ErrNotFound
	} else if err != nil {
		return a, err
	}
	rows, err := d.Pool.Query(ctx, `SELECT library_id, level FROM library_access WHERE user_id = $1`, userID)
	if err != nil {
		return a, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var level string
		if err := rows.Scan(&id, &level); err != nil {
			return a, err
		}
		a.Levels[id] = level
	}
	return a, rows.Err()
}

// SetUserAccess replaces what an account may see. Libraries left out of
// Levels go back to "view"; levels for unknown libraries are ignored.
func (d *DB) SetUserAccess(ctx context.Context, userID int64, a catalog.UserAccess) error {
	tx, err := d.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	tag, err := tx.Exec(ctx, `UPDATE users SET age_limit = NULLIF($2, ''), rating_region = NULLIF(upper($3), ''), allow_unrated = $4 WHERE id = $1`,
		userID, strings.TrimSpace(a.AgeLimit), strings.TrimSpace(a.Region), a.AllowUnrated)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return catalog.ErrNotFound
	}
	if _, err := tx.Exec(ctx, `DELETE FROM library_access WHERE user_id = $1`, userID); err != nil {
		return err
	}
	// Every level is stored, "view" too: an adult library is hidden when it
	// has no row, so View has to be written down for it to stick.
	for lib, level := range a.Levels {
		if _, err := tx.Exec(ctx, `INSERT INTO library_access (user_id, library_id, level)
			SELECT $1, id, $3 FROM libraries WHERE id = $2`, userID, lib, level); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

// RatingsInUse lists the age ratings titles have in a region, for working
// out which pass a limit.
func (d *DB) RatingsInUse(ctx context.Context, region string, subscribed bool) ([]string, error) {
	rows, err := d.Pool.Query(ctx, `SELECT DISTINCT r FROM (SELECT `+ratingExpr("$1::text", "$2::boolean")+` AS r FROM titles t) x WHERE r <> ''`,
		strings.ToUpper(region), subscribed)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var r string
		if err := rows.Scan(&r); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// TitleGate returns a title's library and its age rating in a region, to
// check one viewer may open it; catalog.ErrNotFound if there's no title.
func (d *DB) TitleGate(ctx context.Context, titleID int64, region string, subscribed bool) (int64, string, error) {
	var lib int64
	var rating string
	err := d.Pool.QueryRow(ctx, `SELECT t.library_id, `+ratingExpr("$2::text", "$3::boolean")+` FROM titles t WHERE t.id = $1`,
		titleID, strings.ToUpper(region), subscribed).Scan(&lib, &rating)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, "", catalog.ErrNotFound
	}
	return lib, rating, err
}

// VersionTitle returns the title a file belongs to (through its edition,
// episode or track) and whether the file is marked explicit;
// catalog.ErrNotFound if there's no such file.
func (d *DB) VersionTitle(ctx context.Context, versionID int64) (int64, bool, error) {
	var id int64
	var explicit bool
	err := d.Pool.QueryRow(ctx, `SELECT e.title_id, COALESCE(v.explicit, v.explicit_shared, false) FROM versions v JOIN editions e ON e.id = v.edition_id WHERE v.id = $1`,
		versionID).Scan(&id, &explicit)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, false, catalog.ErrNotFound
	}
	return id, explicit, err
}
