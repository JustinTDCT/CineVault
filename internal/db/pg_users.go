package db

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/JustinTDCT/CineVault/internal/catalog"
)

const userColumns = `id, kind, name, coalesce(email, ''), is_admin, pin_hash IS NOT NULL, disabled_at IS NOT NULL, created_at,
	parent_id, expires_at, switch_needs_pin`

func scanUser(row pgx.Row, extra ...any) (catalog.User, error) {
	var u catalog.User
	err := row.Scan(append([]any{&u.ID, &u.Kind, &u.Name, &u.Email, &u.IsAdmin, &u.HasPIN, &u.Disabled, &u.CreatedAt,
		&u.ParentID, &u.ExpiresAt, &u.SwitchNeedsPIN}, extra...)...)
	if errors.Is(err, pgx.ErrNoRows) {
		return u, catalog.ErrNotFound
	}
	return u, err
}

// conflict turns a unique-email or one-owner violation into ErrConflict.
func conflict(err error) error {
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "23505" {
		return catalog.ErrConflict
	}
	return err
}

// CountUsers returns how many accounts there are (0 before setup).
func (d *DB) CountUsers(ctx context.Context) (int, error) {
	var n int
	err := d.Pool.QueryRow(ctx, `SELECT count(*) FROM users`).Scan(&n)
	return n, err
}

// CreateUser adds an account. A taken email, or a second owner, is
// catalog.ErrConflict.
func (d *DB) CreateUser(ctx context.Context, n catalog.NewUser) (catalog.User, error) {
	var email, pin, pw *string
	if e := strings.ToLower(strings.TrimSpace(n.Email)); e != "" {
		email = &e
	}
	if n.PINHash != "" {
		pin = &n.PINHash
	}
	if n.PasswordHash != "" {
		pw = &n.PasswordHash
	}
	// The owner takes the progress saved before accounts (decision 13).
	u, err := scanUser(d.Pool.QueryRow(ctx, `
		WITH u AS (
		    INSERT INTO users (kind, name, email, password_hash, pin_hash, is_admin, parent_id, expires_at)
		    VALUES ($1, $2, $3, $4, $5, $6, $7, $8) RETURNING *),
		p AS (UPDATE playback_progress SET user_id = (SELECT id FROM u)
		      WHERE user_id IS NULL AND (SELECT kind FROM u) = 'owner'),
		k AS (UPDATE kept_progress SET user_id = (SELECT id FROM u)
		      WHERE user_id IS NULL AND (SELECT kind FROM u) = 'owner')
		SELECT `+userColumns+` FROM u`,
		n.Kind, strings.TrimSpace(n.Name), email, pw, pin, n.IsAdmin || n.Kind == catalog.UserOwner, n.ParentID, n.ExpiresAt))
	return u, conflict(err)
}

// User returns one account, or catalog.ErrNotFound.
func (d *DB) User(ctx context.Context, id int64) (catalog.User, error) {
	return scanUser(d.Pool.QueryRow(ctx, `SELECT `+userColumns+` FROM users WHERE id = $1`, id))
}

// Users lists every account: the owner first, then by name.
func (d *DB) Users(ctx context.Context) ([]catalog.User, error) {
	rows, err := d.Pool.Query(ctx, `SELECT `+userColumns+` FROM users
		ORDER BY kind <> 'owner', lower(name), id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []catalog.User{}
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

// UserForSignIn returns the account with an email and its password hash,
// or catalog.ErrNotFound.
func (d *DB) UserForSignIn(ctx context.Context, email string) (catalog.User, string, error) {
	var hash string
	u, err := scanUser(d.Pool.QueryRow(ctx, `SELECT `+userColumns+`, coalesce(password_hash, '') FROM users WHERE email = $1`,
		strings.ToLower(strings.TrimSpace(email))), &hash)
	return u, hash, err
}

// Secrets returns an account's password and PIN hashes ("" when unset).
func (d *DB) Secrets(ctx context.Context, id int64) (password, pin string, err error) {
	err = d.Pool.QueryRow(ctx, `SELECT coalesce(password_hash, ''), coalesce(pin_hash, '') FROM users WHERE id = $1`, id).Scan(&password, &pin)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", "", catalog.ErrNotFound
	}
	return password, pin, err
}

// UpdateUser changes an account's name, email, admin flag or disabled
// state. Disabling it signs it out everywhere.
func (d *DB) UpdateUser(ctx context.Context, id int64, up catalog.UserUpdate) (catalog.User, error) {
	var email *string
	if up.Email != nil {
		e := strings.ToLower(strings.TrimSpace(*up.Email))
		email = &e
	}
	var name *string
	if up.Name != nil {
		n := strings.TrimSpace(*up.Name)
		name = &n
	}
	tx, err := d.Pool.Begin(ctx)
	if err != nil {
		return catalog.User{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	// Expires: nil leaves it, "" clears it, a date sets the end of that day
	// (UTC).
	var expires *time.Time
	clearExpiry := false
	if up.Expires != nil {
		if *up.Expires == "" {
			clearExpiry = true
		} else if t, err := time.Parse("2006-01-02", *up.Expires); err == nil {
			t = t.Add(24 * time.Hour)
			expires = &t
		}
	}
	u, err := scanUser(tx.QueryRow(ctx, `
		UPDATE users SET name = coalesce($2, name), email = coalesce($3, email), is_admin = coalesce($4, is_admin),
		       disabled_at = CASE WHEN $5::boolean IS NULL THEN disabled_at
		                          WHEN $5 THEN coalesce(disabled_at, now()) ELSE NULL END,
		       expires_at = CASE WHEN $7 THEN NULL ELSE coalesce($6, expires_at) END,
		       switch_needs_pin = coalesce($8, switch_needs_pin)
		WHERE id = $1 RETURNING `+userColumns, id, name, email, up.IsAdmin, up.Disabled, expires, clearExpiry, up.SwitchNeedsPIN))
	if err != nil {
		return u, conflict(err)
	}
	if u.Disabled {
		if _, err := tx.Exec(ctx, `DELETE FROM device_sessions WHERE user_id = $1`, id); err != nil {
			return u, err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM profile_sessions WHERE user_id = $1`, id); err != nil {
			return u, err
		}
	}
	return u, tx.Commit(ctx)
}

// SetPassword replaces an account's password hash and signs its devices
// out, except the one given (the device changing it), if any.
func (d *DB) SetPassword(ctx context.Context, id int64, hash string, keepDevice []byte) error {
	tx, err := d.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	tag, err := tx.Exec(ctx, `UPDATE users SET password_hash = $2 WHERE id = $1`, id, hash)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return catalog.ErrNotFound
	}
	if _, err := tx.Exec(ctx, `DELETE FROM device_sessions WHERE user_id = $1 AND token_sha256 IS DISTINCT FROM $2`, id, keepDevice); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// SetPIN replaces an account's PIN hash ("" removes the PIN).
func (d *DB) SetPIN(ctx context.Context, id int64, hash string) error {
	var pin *string
	if hash != "" {
		pin = &hash
	}
	tag, err := d.Pool.Exec(ctx, `UPDATE users SET pin_hash = $2 WHERE id = $1`, id, pin)
	if err == nil && tag.RowsAffected() == 0 {
		return catalog.ErrNotFound
	}
	return err
}

// DeleteUser removes an account and its sessions. The owner can't be
// removed (catalog.ErrConflict).
func (d *DB) DeleteUser(ctx context.Context, id int64) error {
	tag, err := d.Pool.Exec(ctx, `DELETE FROM users WHERE id = $1 AND kind <> 'owner'`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		if _, err := d.User(ctx, id); err == nil {
			return catalog.ErrConflict
		}
		return catalog.ErrNotFound
	}
	return nil
}

// CreateDeviceSession records a signed-in device.
func (d *DB) CreateDeviceSession(ctx context.Context, sum []byte, userID int64, expires time.Time) error {
	_, err := d.Pool.Exec(ctx, `INSERT INTO device_sessions (token_sha256, user_id, expires_at) VALUES ($1, $2, $3)`,
		sum, userID, expires)
	return err
}

// DeviceSession returns a signed-in device that hasn't expired, whose
// account isn't disabled, or catalog.ErrNotFound.
func (d *DB) DeviceSession(ctx context.Context, sum []byte) (catalog.Session, error) {
	var s catalog.Session
	err := d.Pool.QueryRow(ctx, `
		SELECT s.user_id, s.last_seen_at, s.expires_at FROM device_sessions s JOIN users u ON u.id = s.user_id
		WHERE s.token_sha256 = $1 AND s.expires_at > now() AND u.disabled_at IS NULL
		  AND (u.expires_at IS NULL OR u.expires_at > now())`, sum).Scan(&s.UserID, &s.LastSeenAt, &s.ExpiresAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return s, catalog.ErrNotFound
	}
	return s, err
}

// CreateProfileSession records the profile chosen on a device.
func (d *DB) CreateProfileSession(ctx context.Context, sum, deviceSum []byte, userID int64, expires time.Time) error {
	_, err := d.Pool.Exec(ctx, `INSERT INTO profile_sessions (token_sha256, device_token_sha256, user_id, expires_at)
		VALUES ($1, $2, $3, $4)`, sum, deviceSum, userID, expires)
	return err
}

// ProfileSession returns a chosen profile that hasn't expired, on a device
// still signed in, for an account that isn't disabled, or
// catalog.ErrNotFound.
func (d *DB) ProfileSession(ctx context.Context, sum []byte) (catalog.Session, error) {
	var s catalog.Session
	err := d.Pool.QueryRow(ctx, `
		SELECT p.user_id, p.last_seen_at, p.expires_at, p.device_token_sha256
		FROM profile_sessions p JOIN users u ON u.id = p.user_id
		JOIN device_sessions dv ON dv.token_sha256 = p.device_token_sha256
		WHERE p.token_sha256 = $1 AND p.expires_at > now() AND dv.expires_at > now() AND u.disabled_at IS NULL
		  AND (u.expires_at IS NULL OR u.expires_at > now())`, sum).
		Scan(&s.UserID, &s.LastSeenAt, &s.ExpiresAt, &s.DeviceSum)
	if errors.Is(err, pgx.ErrNoRows) {
		return s, catalog.ErrNotFound
	}
	return s, err
}

// TouchSessions moves a device's and a profile's expiry on after use.
func (d *DB) TouchSessions(ctx context.Context, deviceSum, profileSum []byte, deviceExpires, profileExpires time.Time) error {
	if _, err := d.Pool.Exec(ctx, `UPDATE device_sessions SET last_seen_at = now(), expires_at = $2 WHERE token_sha256 = $1`,
		deviceSum, deviceExpires); err != nil {
		return err
	}
	if profileSum == nil {
		return nil
	}
	_, err := d.Pool.Exec(ctx, `UPDATE profile_sessions SET last_seen_at = now(), expires_at = $2 WHERE token_sha256 = $1`,
		profileSum, profileExpires)
	return err
}

// DeleteProfileSession ends a chosen profile (Switch profile).
func (d *DB) DeleteProfileSession(ctx context.Context, sum []byte) error {
	_, err := d.Pool.Exec(ctx, `DELETE FROM profile_sessions WHERE token_sha256 = $1`, sum)
	return err
}

// DeleteDeviceSession signs a device out, with its profile.
func (d *DB) DeleteDeviceSession(ctx context.Context, sum []byte) error {
	_, err := d.Pool.Exec(ctx, `DELETE FROM device_sessions WHERE token_sha256 = $1`, sum)
	return err
}

// DeleteExpiredSessions removes sessions past their expiry.
func (d *DB) DeleteExpiredSessions(ctx context.Context) (int64, error) {
	a, err := d.Pool.Exec(ctx, `DELETE FROM profile_sessions WHERE expires_at <= now()`)
	if err != nil {
		return 0, err
	}
	b, err := d.Pool.Exec(ctx, `DELETE FROM device_sessions WHERE expires_at <= now()`)
	if err != nil {
		return 0, err
	}
	return a.RowsAffected() + b.RowsAffected(), nil
}

// UserHomeLayout returns a person's own Home layout, or nil when they use
// the server's default.
func (d *DB) UserHomeLayout(ctx context.Context, id int64) (*catalog.HomeLayout, error) {
	var raw []byte
	err := d.Pool.QueryRow(ctx, `SELECT home_layout FROM users WHERE id = $1`, id).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, catalog.ErrNotFound
	}
	if err != nil || raw == nil {
		return nil, err
	}
	var l catalog.HomeLayout
	if err := json.Unmarshal(raw, &l); err != nil {
		return nil, err
	}
	return &l, nil
}

// SetUserHomeLayout saves a person's own Home layout; nil goes back to the
// server's default.
func (d *DB) SetUserHomeLayout(ctx context.Context, id int64, l *catalog.HomeLayout) error {
	var raw []byte
	if l != nil {
		var err error
		if raw, err = json.Marshal(l); err != nil {
			return err
		}
	}
	tag, err := d.Pool.Exec(ctx, `UPDATE users SET home_layout = $2::jsonb WHERE id = $1`, id, raw)
	if err == nil && tag.RowsAffected() == 0 {
		return catalog.ErrNotFound
	}
	return err
}
