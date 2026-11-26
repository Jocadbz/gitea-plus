package profiles

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"gitea-plus/internal/store"
)

func TestSettingsIsolationAndVersion(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	if err := store.Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO users(gitea_id,login,login_key) VALUES(1,'a','a'),(2,'b','b')`); err != nil {
		t.Fatal(err)
	}
	s := SettingsStore{DB: db}
	first, err := s.Ensure(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	second, err := s.Ensure(ctx, 2)
	if err != nil {
		t.Fatal(err)
	}
	accent := "#123456"
	changed := first
	changed.Accent = &accent
	if _, err := s.Update(ctx, changed); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Update(ctx, first); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale settings accepted: %v", err)
	}
	got, err := s.Get(ctx, 2)
	if err != nil || got.Version != second.Version || got.Accent != nil {
		t.Fatalf("other user modified: %+v %v", got, err)
	}
}
