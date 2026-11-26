package invites

import (
	"context"
	"errors"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"gitea-plus/internal/store"
)

func TestConcurrentReservationAndRecovery(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "invites.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	if err := store.Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO users(gitea_id, login, login_key) VALUES (1,'admin','admin')`); err != nil {
		t.Fatal(err)
	}
	s := Store{DB: db}
	id, token, err := s.Create(ctx, 1, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	var successes atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _, err := s.Reserve(ctx, token, "newuser")
			if err == nil {
				successes.Add(1)
			} else if !errors.Is(err, ErrUnavailable) {
				t.Errorf("reserve: %v", err)
			}
		}()
	}
	wg.Wait()
	if successes.Load() != 1 {
		t.Fatalf("got %d successful reservations", successes.Load())
	}
	if err := s.Revoke(ctx, id, 1); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("reserved invitation revoked: %v", err)
	}
	if count, err := s.RecoverInterrupted(ctx); err != nil || count != 1 {
		t.Fatalf("recovery: %d %v", count, err)
	}
	var state string
	if err := db.QueryRow(`SELECT state FROM invites WHERE id=?`, id).Scan(&state); err != nil || state != "uncertain" {
		t.Fatalf("state: %s %v", state, err)
	}
	if _, _, err := s.Reserve(ctx, token, "newuser"); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("uncertain invitation reused: %v", err)
	}
}

func TestRevoke(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "invites.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	if err := store.Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO users(gitea_id, login, login_key) VALUES (1,'admin','admin')`); err != nil {
		t.Fatal(err)
	}
	s := Store{DB: db}
	id, token, err := s.Create(ctx, 1, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Revoke(ctx, id, 1); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Reserve(ctx, token, "newuser"); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("revoked invitation usable: %v", err)
	}
	var count int
	if err := db.QueryRow(`SELECT count(*) FROM audit_events WHERE action='invite.revoke'`).Scan(&count); err != nil || count != 1 {
		t.Fatalf("audit missing: %d %v", count, err)
	}
}
