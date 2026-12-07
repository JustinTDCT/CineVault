package db

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"github.com/JustinTDCT/CineVault/internal/catalog"
)

// Signed-in devices and where they were last seen (migration 0049).

// NoteDevice records where a device was seen.
func (d *DB) NoteDevice(ctx context.Context, sum []byte, ip string, home bool, agent string) error {
	_, err := d.Pool.Exec(ctx, `UPDATE device_sessions SET last_ip = NULLIF($2, ''), last_home = $3, user_agent = COALESCE(NULLIF($4, ''), user_agent)
		WHERE token_sha256 = $1`, sum, ip, home, agent)
	return err
}

// Devices lists signed-in devices that haven't run out: one person's, or
// everyone's (userID 0), most recently seen first.
func (d *DB) Devices(ctx context.Context, userID int64) ([]catalog.Device, error) {
	rows, err := d.Pool.Query(ctx, `
		SELECT ds.id, ds.user_id, u.name, ds.created_at, ds.last_seen_at, COALESCE(ds.last_ip, ''), ds.last_home, COALESCE(ds.user_agent, '')
		FROM device_sessions ds JOIN users u ON u.id = ds.user_id
		WHERE ds.expires_at > now() AND ($1::bigint = 0 OR ds.user_id = $1)
		ORDER BY ds.last_seen_at DESC`, userID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (catalog.Device, error) {
		var x catalog.Device
		return x, r.Scan(&x.ID, &x.UserID, &x.UserName, &x.Created, &x.LastSeen, &x.LastIP, &x.LastHome, &x.UserAgent)
	})
}

// SignOutDevice ends a device's sign-in (and its profile): the person's
// own, or anyone's (userID 0).
func (d *DB) SignOutDevice(ctx context.Context, id, userID int64) (bool, error) {
	tag, err := d.Pool.Exec(ctx, `DELETE FROM device_sessions WHERE id = $1 AND ($2::bigint = 0 OR user_id = $2)`, id, userID)
	return tag.RowsAffected() > 0, err
}

// DeviceID is a signed-in device's ID.
func (d *DB) DeviceID(ctx context.Context, sum []byte) (int64, error) {
	var id int64
	err := d.Pool.QueryRow(ctx, `SELECT id FROM device_sessions WHERE token_sha256 = $1`, sum).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil
	}
	return id, err
}
