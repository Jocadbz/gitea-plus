package auth

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"gitea-plus/internal/store"
)

func TestVaultBindsTokensToSessions(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "vault.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	if err := store.Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO users(gitea_id,login,login_key) VALUES(1,'alice','alice')`); err != nil {
		t.Fatal(err)
	}
	s := Sessions{DB: db, Idle: time.Hour, Absolute: 2 * time.Hour}
	token, _, err := s.Create(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	v := TokenVault{DB: db, Key: make([]byte, 32)}
	if err := v.Put(ctx, token, "sample-oauth-token"); err != nil {
		t.Fatal(err)
	}
	value, err := v.Get(ctx, token)
	if err != nil || value != "sample-oauth-token" {
		t.Fatalf("cannot recover token: %v", err)
	}
	var ciphertext []byte
	if err := db.QueryRow(`SELECT token_ciphertext FROM sessions`).Scan(&ciphertext); err != nil || string(ciphertext) == value {
		t.Fatal("token stored without encryption")
	}
	other, _, err := s.Create(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := v.Get(ctx, other); !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("token leaked to another session: %v", err)
	}
}
