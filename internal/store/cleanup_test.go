package store

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

func TestCleanupKeepsReservedInvites(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "cleanup.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	if err := Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`INSERT INTO users(gitea_id,login,login_key) VALUES (1,'admin','admin');
		INSERT INTO invites(id,token_hash,issued_by,created_at,expires_at,state)
		VALUES ('a',zeroblob(32),1,0,10,'available'),('b',randomblob(32),1,0,10,'reserved')`)
	if err != nil {
		t.Fatal(err)
	}
	if err := Cleanup(ctx, db, time.Unix(11, 0)); err != nil {
		t.Fatal(err)
	}
	var first, second string
	if err := db.QueryRow(`SELECT state FROM invites WHERE id='a'`).Scan(&first); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT state FROM invites WHERE id='b'`).Scan(&second); err != nil {
		t.Fatal(err)
	}
	if first != "expired" || second != "reserved" {
		t.Fatalf("unexpected invite states: %s, %s", first, second)
	}
}
