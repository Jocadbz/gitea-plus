package web

import (
	"context"
	"net/http"
	"sync/atomic"
	"testing"
	"time"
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
