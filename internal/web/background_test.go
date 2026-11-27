package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"gitea-plus/internal/gitea"
	"gitea-plus/internal/store"
)

func TestBackgroundScanIsDeduplicated(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	started := make(chan struct{})
	release := make(chan struct{})
	var calls atomic.Int32
	b := newBackgroundScans(ctx, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		close(started)
		<-release
		w.WriteHeader(http.StatusOK)
	})
	if b.visit("alice") {
		t.Fatal("new scan should be pending")
	}
	<-started
	if b.visit("alice") {
		t.Fatal("running scan should be pending")
	}
	close(release)
	deadline := time.NewTimer(time.Second)
	defer deadline.Stop()
	ticker := time.NewTicker(time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-deadline.C:
			t.Fatal("scan did not complete")
		case <-ticker.C:
			if b.visit("alice") {
				if calls.Load() != 1 {
					t.Fatalf("duplicate scans: %d", calls.Load())
				}
				return
			}
		}
	}
}

func TestBackgroundStatsEndpoint(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/users/alice":
			_, _ = w.Write([]byte(`{"id":1,"login":"alice","visibility":"public","type":"User"}`))
		case "/api/v1/users/alice/repos":
			_, _ = w.Write([]byte(`[]`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer upstream.Close()
	db, err := store.Open(filepath.Join(t.TempDir(), "stats.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := store.Migrate(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	client, err := gitea.NewPublicClient(upstream.URL)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	handler := HandlerWithOptions(db, client, Options{Background: ctx})
	request := func() int {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/-/plus/api/v1/profiles/alice/stats", nil))
		return rec.Code
	}
	if status := request(); status != http.StatusAccepted {
		t.Fatalf("initial scan was not queued: %d", status)
	}
	deadline := time.NewTimer(time.Second)
	defer deadline.Stop()
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-deadline.C:
			t.Fatal("background statistics did not become ready")
		case <-ticker.C:
			if status := request(); status == http.StatusOK {
				return
			} else if status != http.StatusAccepted {
				t.Fatalf("unexpected status: %d", status)
			}
		}
	}
}
