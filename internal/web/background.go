package web

import (
	"context"
	"io"
	"net/http"
	"sync"
	"time"
)

type scanState struct {
	queued   bool
	ready    bool
	lastRun  time.Time
	lastSeen time.Time
}

// backgroundScans refreshes recently viewed profiles. The repository cache
// remains in memory and is reused only when the public branch HEAD is unchanged.
type backgroundScans struct {
	mu      sync.Mutex
	users   map[string]scanState
	queue   chan string
	collect http.HandlerFunc
}

func newBackgroundScans(ctx context.Context, collect http.HandlerFunc) *backgroundScans {
	b := &backgroundScans{users: make(map[string]scanState), queue: make(chan string, 100), collect: collect}
	go b.run(ctx)
	return b
}

func (b *backgroundScans) enqueueLocked(login string, s scanState) scanState {
	if !s.queued {
		select {
		case b.queue <- login:
			s.queued = true
		default:
		}
	}
	return s
}

func (b *backgroundScans) visit(login string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	now := time.Now()
	s, ok := b.users[login]
	if !ok && len(b.users) >= 1000 {
		return false
	}
	s.lastSeen = now
	if !s.ready && (s.lastRun.IsZero() || now.Sub(s.lastRun) >= time.Minute) {
		s = b.enqueueLocked(login, s)
	}
	b.users[login] = s
	return s.ready
}

func (b *backgroundScans) run(ctx context.Context) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case login := <-b.queue:
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://localhost/", nil)
			if err != nil {
				continue
			}
			req.SetPathValue("login", login)
			w := &discardResponse{headers: make(http.Header)}
			b.collect(w, req)
			b.mu.Lock()
			s := b.users[login]
			s.queued = false
			s.lastRun = time.Now()
			s.ready = w.status == 0 || w.status == http.StatusOK
			b.users[login] = s
			b.mu.Unlock()
		case now := <-ticker.C:
			b.mu.Lock()
			for login, s := range b.users {
				if now.Sub(s.lastSeen) > 24*time.Hour {
					delete(b.users, login)
				} else if now.Sub(s.lastRun) >= 30*time.Minute {
					b.users[login] = b.enqueueLocked(login, s)
				}
			}
			b.mu.Unlock()
		}
	}
}

type discardResponse struct {
	headers http.Header
	status  int
}

func (w *discardResponse) Header() http.Header         { return w.headers }
func (w *discardResponse) WriteHeader(status int)      { w.status = status }
func (w *discardResponse) Write(p []byte) (int, error) { return io.Discard.Write(p) }
