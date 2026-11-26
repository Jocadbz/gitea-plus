package store

import (
	"context"
	"database/sql"
	"time"
)

// Cleanup removes expired transient credentials and expires unused invites.
// It deliberately never releases an in-progress invitation.
func Cleanup(ctx context.Context, db *sql.DB, now time.Time) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	ts := now.UTC().Unix()
	if _, err := tx.ExecContext(ctx, `DELETE FROM sessions WHERE expires_at<=? OR absolute_expires_at<=?`, ts, ts); err != nil {
		return err
	}
	for _, query := range []string{`DELETE FROM oauth_states WHERE expires_at<=?`, `UPDATE invites SET state='expired' WHERE state='available' AND expires_at<=?`} {
		_, err := tx.ExecContext(ctx, query, ts)
		if err != nil {
			return err
		}
	}
	return tx.Commit()
}
