package auth

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"path/filepath"
	"testing"

	"gitea-plus/internal/store"
)

func TestOAuthStateOneTimeAndPKCE(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "oauth.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	if err := store.Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	s := OAuthStates{DB: db, Key: make([]byte, 32)}
	_, binding, _ := randomToken()
	state, challenge, err := s.Begin(ctx, binding, "/-/plus/settings")
	if err != nil {
		t.Fatal(err)
	}
	verifier, path, err := s.Consume(ctx, state, binding)
	if err != nil || path != "/-/plus/settings" {
		t.Fatalf("consume: %q %v", path, err)
	}
	sum := sha256.Sum256([]byte(verifier))
	if base64.RawURLEncoding.EncodeToString(sum[:]) != challenge {
		t.Fatal("PKCE challenge mismatch")
	}
	if _, _, err := s.Consume(ctx, state, binding); err == nil {
		t.Fatal("state replay accepted")
	}
}

func TestReturnPaths(t *testing.T) {
	for _, path := range []string{"//evil.example", "/%2f%2fevil", "/a/../b", "/\\evil", "https://evil", "/x?y=z"} {
		if SafeReturnPath(path) {
			t.Errorf("accepted %q", path)
		}
	}
	if !SafeReturnPath("/-/plus/settings") {
		t.Fatal("rejected safe path")
	}
}
