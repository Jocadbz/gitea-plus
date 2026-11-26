package auth

import (
	"context"
	"errors"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"gitea-plus/internal/store"
)

func TestSessionLifecycle(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	if err := store.Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO users(gitea_id, login, login_key) VALUES (1, 'alice', 'alice')`); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	s := Sessions{DB: db, Idle: time.Hour, Absolute: 2 * time.Hour, Now: func() time.Time { return now }}
	token, created, err := s.Create(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	var stored []byte
	if err := db.QueryRow(`SELECT token_hash FROM sessions`).Scan(&stored); err != nil || string(stored) == token {
		t.Fatal("token was not stored as a hash")
	}
	now = now.Add(59 * time.Minute)
	got, err := s.Get(ctx, token)
	if err != nil || got != created {
		t.Fatalf("session refresh: %+v, %v", got, err)
	}
	now = now.Add(61 * time.Minute)
	if _, err := s.Get(ctx, token); !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("absolute expiry not enforced: %v", err)
	}
	if err := s.Revoke(ctx, token); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get(ctx, token); !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("revoked session accepted: %v", err)
	}
}

func TestCSRF(t *testing.T) {
	r := httptest.NewRequest("POST", "https://git.example/-/plus/settings", nil)
	r.Header.Set("Origin", "https://git.example")
	if !CheckCSRF(r, "https://git.example", "secret", "secret") {
		t.Fatal("valid origin and token rejected")
	}
	r.Header.Set("Origin", "https://evil.example")
	if CheckCSRF(r, "https://git.example", "secret", "secret") {
		t.Fatal("foreign origin accepted")
	}
	r.Header.Del("Origin")
	r.Header.Set("Referer", "https://git.example/-/plus/settings")
	if !CheckCSRF(r, "https://git.example", "secret", "secret") || CheckCSRF(r, "https://git.example", "secret", "wrong") {
		t.Fatal("referer or token check failed")
	}
}
