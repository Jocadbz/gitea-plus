// Package jobs provides a bounded, deduplicating worker queue.
package jobs

import (
	"context"
	"errors"
	"sync"
)

var (
	ErrFull   = errors.New("job queue full")
	ErrClosed = errors.New("job queue closed")
)

type Queue struct {
	mu      sync.Mutex
	pending map[int64]struct{}
	jobs    chan int64
	closed  bool
	wg      sync.WaitGroup
}

// New starts bounded workers. Work must honor context cancellation and should
// impose a job-specific timeout on upstream requests.
func New(ctx context.Context, workers, capacity int, work func(context.Context, int64)) (*Queue, error) {
	if workers < 1 || capacity < 1 || work == nil || ctx == nil {
		return nil, errors.New("invalid queue configuration")
	}
	q := &Queue{pending: make(map[int64]struct{}), jobs: make(chan int64, capacity)}
	for i := 0; i < workers; i++ {
		q.wg.Add(1)
		go func() {
			defer q.wg.Done()
			for {
				select {
				case <-ctx.Done():
					return
				case id, ok := <-q.jobs:
					if !ok {
						return
					}
					if ctx.Err() != nil {
						return
					}
					work(ctx, id)
					q.mu.Lock()
					delete(q.pending, id)
					q.mu.Unlock()
				}
			}
		}()
	}
	return q, nil
}

// Enqueue returns false without error when the user is already queued/running.
func (q *Queue) Enqueue(id int64) (bool, error) {
	if id <= 0 {
		return false, errors.New("invalid user ID")
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.closed {
		return false, ErrClosed
	}
	if _, ok := q.pending[id]; ok {
		return false, nil
	}
	select {
	case q.jobs <- id:
		q.pending[id] = struct{}{}
		return true, nil
	default:
		return false, ErrFull
	}
}

// Close drains accepted jobs. Cancel the queue context first for fast shutdown.
func (q *Queue) Close() {
	q.mu.Lock()
	if !q.closed {
		q.closed = true
		close(q.jobs)
	}
	q.mu.Unlock()
	q.wg.Wait()
}
