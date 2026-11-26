package store

import (
	"context"
	"path/filepath"
	"testing"
)

func TestMigrateIsIdempotentAndEnforcesForeignKeys(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for i := 0; i < 2; i++ {
		if err := Migrate(context.Background(), db); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec("INSERT INTO profiles(user_id, updated_at) VALUES (1, 0)"); err == nil {
		t.Fatal("expected foreign key error")
	}
}
