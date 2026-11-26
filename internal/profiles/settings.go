package profiles

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

var ErrConflict = errors.New("profile version conflict")

type Settings struct {
	UserID        int64
	Accent        *string
	StatsVisible  bool
	BadgesVisible bool
	Version       int64
}

type SettingsStore struct {
	DB *sql.DB
}

// Ensure creates default settings for an already verified user. Callers are
// responsible for identity reconciliation and authorization.
func (s SettingsStore) Ensure(ctx context.Context, userID int64) (Settings, error) {
	_, err := s.DB.ExecContext(ctx, `INSERT INTO profiles(user_id, updated_at)
		VALUES (?, ?) ON CONFLICT(user_id) DO NOTHING`, userID, time.Now().UTC().Unix())
	if err != nil {
		return Settings{}, err
	}
	return s.Get(ctx, userID)
}

func (s SettingsStore) Get(ctx context.Context, userID int64) (Settings, error) {
	var p Settings
	var accent sql.NullString
	err := s.DB.QueryRowContext(ctx, `SELECT user_id, accent, stats_visible, badges_visible, version FROM profiles WHERE user_id=?`, userID).
		Scan(&p.UserID, &accent, &p.StatsVisible, &p.BadgesVisible, &p.Version)
	if err != nil {
		return Settings{}, err
	}
	if accent.Valid {
		p.Accent = &accent.String
	}
	return p, nil
}

// Update performs optimistic concurrency control. Statistics collection and
// snapshot purging must be coordinated by the eventual feature service before
// this method is exposed via HTTP.
func (s SettingsStore) Update(ctx context.Context, p Settings) (Settings, error) {
	if p.UserID <= 0 || p.Version <= 0 || (p.Accent != nil && !ValidAccent(*p.Accent)) {
		return Settings{}, errors.New("invalid profile settings")
	}
	var accent any
	if p.Accent != nil {
		accent = *p.Accent
	}
	result, err := s.DB.ExecContext(ctx, `UPDATE profiles SET accent=?, stats_visible=?, badges_visible=?,
		version=version+1, updated_at=? WHERE user_id=? AND version=?`,
		accent, p.StatsVisible, p.BadgesVisible,
		time.Now().UTC().Unix(), p.UserID, p.Version)
	if err != nil {
		return Settings{}, err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return Settings{}, err
	}
	if n != 1 {
		return Settings{}, ErrConflict
	}
	return s.Get(ctx, p.UserID)
}
