package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"
)

// UpsertUser preserves extension data by immutable Gitea ID. A login collision
// is rejected: callers must verify the old account's status before resolving a
// recycled name, never automatically transfer its extension data.
func UpsertUser(ctx context.Context, db *sql.DB, id int64, login string, created *time.Time) error {
	if id <= 0 || login == "" || len(login) > 255 || strings.TrimSpace(login) != login || strings.ContainsAny(login, "/\\\x00") {
		return errors.New("invalid identity")
	}
	var createdAt any
	if created != nil && !created.IsZero() && !created.After(time.Now().UTC()) {
		createdAt = created.UTC().Unix()
	}
	_, err := db.ExecContext(ctx, `INSERT INTO users(gitea_id,login,login_key,created_at,last_checked_at)
		VALUES(?,?,?,?,?)
		ON CONFLICT(gitea_id) DO UPDATE SET login=excluded.login, login_key=excluded.login_key,
		created_at=COALESCE(excluded.created_at,users.created_at), last_checked_at=excluded.last_checked_at`,
		id, login, strings.ToLower(login), createdAt, time.Now().UTC().Unix())
	return err
}
