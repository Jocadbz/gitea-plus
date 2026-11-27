// Package invites implements the durable portion of the invite state machine.
// It does not expose HTTP handlers or provision accounts.
package invites

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"time"
)

var ErrUnavailable = errors.New("invitation unavailable")

type Store struct {
	DB  *sql.DB
	Now func() time.Time
}

func (s Store) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

func random() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func hashToken(token string) ([32]byte, error) {
	b, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil || len(b) != 32 || base64.RawURLEncoding.EncodeToString(b) != token {
		return [32]byte{}, ErrUnavailable
	}
	return sha256.Sum256(b), nil
}

// Create returns a bearer token once. Authorization is the caller's
// responsibility; no raw token is persisted or placed in audit records.
func (s Store) Create(ctx context.Context, actor int64, lifetime time.Duration) (id, token string, err error) {
	if actor <= 0 || lifetime < time.Minute || lifetime > 30*24*time.Hour {
		return "", "", errors.New("invalid invitation parameters")
	}
	id, err = random()
	if err != nil {
		return "", "", err
	}
	token, err = random()
	if err != nil {
		return "", "", err
	}
	hash, _ := hashToken(token)
	now := s.now()
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return "", "", err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `INSERT INTO invites(id, token_hash, issued_by, created_at, expires_at, state) VALUES (?, ?, ?, ?, ?, 'available')`,
		id, hash[:], actor, now.Unix(), now.Add(lifetime).Unix()); err != nil {
		return "", "", err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO audit_events(actor_user_id, action, target_type, target_id, result, created_at) VALUES (?, 'invite.create', 'invite', ?, 'success', ?)`, actor, id, now.Unix()); err != nil {
		return "", "", err
	}
	if err = tx.Commit(); err != nil {
		return "", "", err
	}
	return id, token, nil
}

// Reserve consumes no network resources and commits before any upstream call.
// Reserved invitations are never automatically reusable.
func (s Store) Reserve(ctx context.Context, token, login string) (id, attempt string, err error) {
	hash, err := hashToken(token)
	if err != nil || login == "" || len(login) > 255 || strings.TrimSpace(login) != login {
		return "", "", ErrUnavailable
	}
	attempt, err = random()
	if err != nil {
		return "", "", err
	}
	now := s.now().Unix()
	err = s.DB.QueryRowContext(ctx, `UPDATE invites SET state='reserved', reserved_at=?, attempt_id=?, requested_login=?
		WHERE token_hash=? AND state='available' AND expires_at>?
		RETURNING id`, now, attempt, login, hash[:], now).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", ErrUnavailable
	}
	if err != nil {
		return "", "", err
	}
	return id, attempt, nil
}

// ConfirmCreated requires an upstream immutable ID from the same attempt.
// A failure leaves the invite reserved for manual investigation.
func (s Store) ConfirmCreated(ctx context.Context, id, attempt string, userID int64) error {
	if userID <= 0 {
		return errors.New("invalid created user ID")
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	now := s.now().Unix()
	res, err := tx.ExecContext(ctx, `UPDATE invites SET state='consumed', consumed_user_id=?, consumed_at=?
		WHERE id=? AND attempt_id=? AND state='reserved'`, userID, now, id, attempt)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return ErrUnavailable
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO audit_events(action,target_type,target_id,result,created_at) VALUES('invite.consume','invite',?,'success',?)`, id, now); err != nil {
		return err
	}
	return tx.Commit()
}

// MarkUncertain permanently blocks reuse after an ambiguous upstream outcome.
func (s Store) MarkUncertain(ctx context.Context, id, attempt string) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `UPDATE invites SET state='uncertain' WHERE id=? AND attempt_id=? AND state='reserved'`, id, attempt)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return ErrUnavailable
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO audit_events(action,target_type,target_id,result,created_at) VALUES('invite.provision','invite',?,'uncertain',?)`, id, s.now().Unix()); err != nil {
		return err
	}
	return tx.Commit()
}

// Resolve records an administrator's manual investigation. A nonzero user ID
// marks confirmed creation; zero revokes the uncertain invitation.
func (s Store) Resolve(ctx context.Context, id string, actor, userID int64, reason string) error {
	reason = strings.TrimSpace(reason)
	if id == "" || actor <= 0 || userID < 0 || reason == "" || len(reason) > 500 {
		return ErrUnavailable
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	now := s.now().Unix()
	var result sql.Result
	if userID > 0 {
		result, err = tx.ExecContext(ctx, `UPDATE invites SET state='consumed', consumed_user_id=?, consumed_at=? WHERE id=? AND state='uncertain'`, userID, now, id)
	} else {
		result, err = tx.ExecContext(ctx, `UPDATE invites SET state='revoked', revoked_at=? WHERE id=? AND state='uncertain'`, now, id)
	}
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil || n != 1 {
		return ErrUnavailable
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO audit_events(actor_user_id,action,target_type,target_id,result,created_at,safe_detail) VALUES (?,'invite.resolve','invite',?,'success',?,?)`, actor, id, now, reason); err != nil {
		return err
	}
	return tx.Commit()
}

// Revoke refuses reservations and consumed invitations. The actor must have
// been verified as an administrator by the caller.
func (s Store) Revoke(ctx context.Context, id string, actor int64) error {
	if id == "" || actor <= 0 {
		return ErrUnavailable
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	now := s.now().Unix()
	result, err := tx.ExecContext(ctx, `UPDATE invites SET state='revoked', revoked_at=? WHERE id=? AND state='available'`, now, id)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count != 1 {
		return ErrUnavailable
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO audit_events(actor_user_id, action, target_type, target_id, result, created_at) VALUES (?, 'invite.revoke', 'invite', ?, 'success', ?)`, actor, id, now); err != nil {
		return err
	}
	return tx.Commit()
}

// RecoverInterrupted converts old reservations to uncertain. This should only
// run at startup before new attempts begin, never while provisioners run.
func (s Store) RecoverInterrupted(ctx context.Context) (int64, error) {
	res, err := s.DB.ExecContext(ctx, `UPDATE invites SET state='uncertain' WHERE state='reserved'`)
	if err != nil {
		return 0, fmt.Errorf("recover invitations: %w", err)
	}
	return res.RowsAffected()
}
