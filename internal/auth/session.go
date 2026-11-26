// Package auth implements local session primitives. A session is not by itself
// proof that the Gitea account is still active or authorized.
package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const CookieName = "gp_session"

var ErrUnauthenticated = errors.New("session unavailable")

type Session struct {
	UserID    int64
	CSRFToken string
}

type Sessions struct {
	DB       *sql.DB
	Idle     time.Duration
	Absolute time.Duration
	Now      func() time.Time
}

func (s Sessions) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

func randomToken() ([]byte, string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return nil, "", err
	}
	return b, base64.RawURLEncoding.EncodeToString(b), nil
}

// Create must only be called after the OAuth identity has been verified and
// the corresponding user record inserted. It does not retain OAuth tokens.
func (s Sessions) Create(ctx context.Context, userID int64) (string, Session, error) {
	if s.DB == nil || userID <= 0 || s.Idle < time.Second || s.Absolute < s.Idle {
		return "", Session{}, errors.New("invalid session configuration")
	}
	raw, token, err := randomToken()
	if err != nil {
		return "", Session{}, err
	}
	csrf, csrfToken, err := randomToken()
	if err != nil {
		return "", Session{}, err
	}
	hash := sha256.Sum256(raw)
	now := s.now()
	_, err = s.DB.ExecContext(ctx, `INSERT INTO sessions
		(token_hash, user_id, csrf_secret, created_at, last_seen_at, expires_at, absolute_expires_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)`, hash[:], userID, csrf, now.Unix(), now.Unix(), now.Add(s.Idle).Unix(), now.Add(s.Absolute).Unix())
	if err != nil {
		return "", Session{}, err
	}
	return token, Session{UserID: userID, CSRFToken: csrfToken}, nil
}

func tokenHash(token string) ([32]byte, error) {
	raw, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil || len(raw) != 32 || base64.RawURLEncoding.EncodeToString(raw) != token {
		return [32]byte{}, ErrUnauthenticated
	}
	return sha256.Sum256(raw), nil
}

// Get atomically refreshes idle expiry without exceeding absolute expiry.
func (s Sessions) Get(ctx context.Context, token string) (Session, error) {
	var result Session
	hash, err := tokenHash(token)
	if err != nil || s.DB == nil || s.Idle < time.Second {
		return result, ErrUnauthenticated
	}
	current := s.now()
	now := current.Unix()
	var csrf []byte
	err = s.DB.QueryRowContext(ctx, `UPDATE sessions
		SET last_seen_at = ?, expires_at = MIN(?, absolute_expires_at)
		WHERE token_hash = ? AND expires_at > ? AND absolute_expires_at > ?
		RETURNING user_id, csrf_secret`, now, current.Add(s.Idle).Unix(), hash[:], now, now).Scan(&result.UserID, &csrf)
	if errors.Is(err, sql.ErrNoRows) {
		return Session{}, ErrUnauthenticated
	}
	if err != nil {
		return Session{}, err
	}
	if len(csrf) != 32 {
		return Session{}, ErrUnauthenticated
	}
	result.CSRFToken = base64.RawURLEncoding.EncodeToString(csrf)
	return result, nil
}

func (s Sessions) Revoke(ctx context.Context, token string) error {
	hash, err := tokenHash(token)
	if err != nil {
		return ErrUnauthenticated
	}
	_, err = s.DB.ExecContext(ctx, `DELETE FROM sessions WHERE token_hash = ?`, hash[:])
	return err
}

func Cookie(value string, maxAge int) *http.Cookie {
	return &http.Cookie{Name: CookieName, Value: value, Path: "/-/plus/", Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode, MaxAge: maxAge}
}

// CheckCSRF requires both a session-bound token and the exact configured origin.
// If Origin is absent, an absolute same-origin Referer is required.
func CheckCSRF(r *http.Request, origin, expectedToken, suppliedToken string) bool {
	if expectedToken == "" || len(expectedToken) != len(suppliedToken) || subtle.ConstantTimeCompare([]byte(expectedToken), []byte(suppliedToken)) != 1 {
		return false
	}
	expected, err := url.Parse(origin)
	if err != nil || expected.Scheme != "https" || expected.Host == "" || expected.User != nil || (expected.Path != "" && expected.Path != "/") || expected.RawQuery != "" || expected.Fragment != "" {
		return false
	}
	raw := r.Header.Get("Origin")
	if raw != "" {
		return raw == strings.TrimSuffix(origin, "/")
	}
	referer, err := url.Parse(r.Referer())
	return err == nil && referer.User == nil && referer.Scheme == expected.Scheme && referer.Host == expected.Host
}
