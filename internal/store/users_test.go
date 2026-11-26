package store

import (
	"context"
	"path/filepath"
	"testing"
)

func TestIdentityRenameAndCollision(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "users.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	if err := Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	if err := UpsertUser(ctx, db, 1, "Alice", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO profiles(user_id,updated_at) VALUES(1,0)`); err != nil {
		t.Fatal(err)
	}
	if err := UpsertUser(ctx, db, 1, "Alicia", nil); err != nil {
		t.Fatal(err)
	}
	if err := UpsertUser(ctx, db, 2, "ALICIA", nil); err == nil {
		t.Fatal("recycled login collision accepted")
	}
	var login string
	if err := db.QueryRow(`SELECT login FROM users JOIN profiles ON users.gitea_id=profiles.user_id WHERE profiles.user_id=1`).Scan(&login); err != nil || login != "Alicia" {
		t.Fatalf("profile lost on rename: %q %v", login, err)
	}
}
