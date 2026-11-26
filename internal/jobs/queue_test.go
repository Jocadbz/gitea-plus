package jobs

import (
	"context"
	"errors"
	"testing"
)

func TestBoundedDeduplicatedQueue(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	q, err := New(context.Background(), 1, 1, func(ctx context.Context, id int64) {
		if id == 1 {
			close(started)
			<-release
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := q.Enqueue(1); !ok || err != nil {
		t.Fatal(ok, err)
	}
	<-started
	if ok, err := q.Enqueue(1); ok || err != nil {
		t.Fatal("running job not deduplicated")
	}
	if ok, err := q.Enqueue(2); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if _, err := q.Enqueue(3); !errors.Is(err, ErrFull) {
		t.Fatalf("expected full queue: %v", err)
	}
	close(release)
	q.Close()
	if _, err := q.Enqueue(4); !errors.Is(err, ErrClosed) {
		t.Fatalf("expected closed queue: %v", err)
	}
}
