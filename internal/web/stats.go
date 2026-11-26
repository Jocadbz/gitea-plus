package web

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"time"

	"gitea-plus/internal/gitea"
	"gitea-plus/internal/stats"
)

// publicStats deliberately computes only language composition for now. It
// never reports missing activity or weekly data as zero.
func publicStats(db *sql.DB, upstream *gitea.Client) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
		defer cancel()
		user, err := upstream.User(ctx, r.PathValue("login"))
		if errors.Is(err, gitea.ErrNotPublic) {
			http.NotFound(w, r)
			return
		}
		if err != nil {
			http.Error(w, "unavailable", http.StatusServiceUnavailable)
			return
		}
		var visible bool
		err = db.QueryRowContext(ctx, `SELECT stats_visible FROM profiles WHERE user_id=?`, user.ID).Scan(&visible)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			http.Error(w, "unavailable", http.StatusServiceUnavailable)
			return
		}
		if err == nil && !visible {
			http.NotFound(w, r)
			return
		}
		first, err := upstream.Repositories(ctx, user, 20)
		if err != nil || !first.Complete || len(first.Items) > 30 {
			http.Error(w, "statistics unavailable", http.StatusServiceUnavailable)
			return
		}
		totals := make(map[string]int64)
		for _, repo := range first.Items {
			if repo.Empty {
				continue
			}
			languages, err := upstream.Languages(ctx, user.Login, repo)
			if err != nil {
				http.Error(w, "statistics unavailable", http.StatusServiceUnavailable)
				return
			}
			for name, count := range languages {
				if count > math.MaxInt64-totals[name] {
					http.Error(w, "statistics unavailable", http.StatusServiceUnavailable)
					return
				}
				totals[name] += count
			}
		}
		// A second anonymous check prevents publishing a result after a known
		// visibility, ownership, or default-branch change during collection.
		again, err := upstream.User(ctx, user.Login)
		if err != nil || again.ID != user.ID {
			http.Error(w, "statistics unavailable", http.StatusServiceUnavailable)
			return
		}
		second, err := upstream.Repositories(ctx, again, 20)
		if err != nil || !second.Complete || !sameRepositories(first.Items, second.Items) {
			http.Error(w, "statistics unavailable", http.StatusServiceUnavailable)
			return
		}
		err = db.QueryRowContext(ctx, `SELECT stats_visible FROM profiles WHERE user_id=?`, user.ID).Scan(&visible)
		if (err == nil && !visible) || (err != nil && !errors.Is(err, sql.ErrNoRows)) {
			http.Error(w, "statistics unavailable", http.StatusServiceUnavailable)
			return
		}
		items, total := stats.Languages(totals)
		if items == nil {
			items = []stats.Language{}
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"schema_version": 1,
			"status":         "partial",
			"scope":          "public_owned_default_branches",
			"languages":      map[string]any{"status": "ready", "total_bytes": total, "items": items},
			"calendar":       map[string]any{"status": "unavailable"},
			"weekly":         map[string]any{"status": "unavailable"},
		})
	}
}

func sameRepositories(a, b []gitea.Repository) bool {
	if len(a) != len(b) {
		return false
	}
	current := make(map[int64]gitea.Repository, len(a))
	for _, repo := range a {
		if _, duplicate := current[repo.ID]; duplicate {
			return false
		}
		current[repo.ID] = repo
	}
	for _, repo := range b {
		previous, ok := current[repo.ID]
		if !ok || previous != repo {
			return false
		}
		delete(current, repo.ID)
	}
	return len(current) == 0
}
