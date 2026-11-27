package web

import (
	"net"
	"net/http"
	"sync"
	"time"
)

// limitRequests bounds expensive or sensitive requests. Behind a reverse proxy,
// the direct proxy address shares the budget; forwarded headers are not
// trusted. The small-server default can be revisited after ingress is verified.
func limitRequests(next http.HandlerFunc) http.HandlerFunc {
	type entry struct {
		start time.Time
		count int
	}
	var mu sync.Mutex
	clients := make(map[string]entry)
	running := make(chan struct{}, 2)
	return func(w http.ResponseWriter, r *http.Request) {
		host, _, err := net.SplitHostPort(r.RemoteAddr)
		if err != nil {
			http.Error(w, "unavailable", http.StatusServiceUnavailable)
			return
		}
		now := time.Now()
		mu.Lock()
		if len(clients) >= 1024 {
			for key, value := range clients {
				if now.Sub(value.start) >= time.Minute {
					delete(clients, key)
				}
			}
		}
		value, exists := clients[host]
		if !exists && len(clients) >= 1024 {
			mu.Unlock()
			http.Error(w, "rate limited", http.StatusTooManyRequests)
			return
		}
		if !exists || now.Sub(value.start) >= time.Minute {
			value = entry{start: now}
		}
		value.count++
		clients[host] = value
		mu.Unlock()
		if value.count > 20 {
			w.Header().Set("Cache-Control", "no-store")
			http.Error(w, "rate limited", http.StatusTooManyRequests)
			return
		}
		select {
		case running <- struct{}{}:
			defer func() { <-running }()
		default:
			w.Header().Set("Cache-Control", "no-store")
			http.Error(w, "statistics busy", http.StatusServiceUnavailable)
			return
		}
		next(w, r)
	}
}
