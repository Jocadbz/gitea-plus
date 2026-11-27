package web

import (
	"context"
	"database/sql"
	"errors"
)

// Missing flags default to enabled; configuration remains the ultimate gate
// for invitation provisioning.
func featureEnabled(ctx context.Context, db *sql.DB, name string) (bool, error) {
	var enabled bool
	err := db.QueryRowContext(ctx, `SELECT enabled FROM feature_flags WHERE name=?`, name).Scan(&enabled)
	if errors.Is(err, sql.ErrNoRows) {
		return true, nil
	}
	return enabled, err
}
