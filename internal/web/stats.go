package web

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"time"

	"gitea-plus/internal/badges"
	"gitea-plus/internal/gitea"
	"gitea-plus/internal/stats"
)

// publicStats computes bounded, uncached public statistics. Large histories
// produce explicit partial coverage rather than unbounded requests.
func publicStats(db *sql.DB, upstream *gitea.Client, options Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		ctx, cancel := context.WithTimeout(r.Context(), options.StatsTimeout)
		defer cancel()
		enabled, err := featureEnabled(ctx, db, "statistics")
		if err != nil || !enabled {
			http.NotFound(w, r)
			return
		}
		user, err := upstream.User(ctx, r.PathValue("login"))
		if errors.Is(err, gitea.ErrNotPublic) {
			http.NotFound(w, r)
			return
		}
		if err != nil {
			http.Error(w, "unavailable", http.StatusServiceUnavailable)
			return
		}
		var visible, badgesVisible bool
		err = db.QueryRowContext(ctx, `SELECT stats_visible,badges_visible FROM profiles WHERE user_id=?`, user.ID).Scan(&visible, &badgesVisible)
		if errors.Is(err, sql.ErrNoRows) {
			badgesVisible = true
		}
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			http.Error(w, "unavailable", http.StatusServiceUnavailable)
			return
		}
		if err == nil && !visible {
			http.NotFound(w, r)
			return
		}
		first, err := upstream.Repositories(ctx, user, 20)
		if err != nil || !first.Complete {
			http.Error(w, "statistics unavailable", http.StatusServiceUnavailable)
			return
		}
		totals := make(map[string]int64)
		var commits []stats.Commit
		heads := make(map[int64]string)
		activityAvailable := true
		selected := first.Items
		if len(selected) > options.MaxRepositories {
			selected = selected[:options.MaxRepositories]
		}
		activityComplete := len(selected) == len(first.Items)
		languagesComplete := activityComplete
		languageMissing := 0
		languageScanned := 0
		unresolved := 0
		for _, repo := range selected {
			if repo.Empty {
				continue
			}
			languages, err := upstream.Languages(ctx, user.Login, repo)
			if err != nil {
				languagesComplete = false
				languageMissing++
			} else {
				languageScanned++
				for name, count := range languages {
					if count > math.MaxInt64-totals[name] {
						http.Error(w, "statistics unavailable", http.StatusServiceUnavailable)
						return
					}
					totals[name] += count
				}
			}
			complete := false
			for page := 1; page <= options.MaxPagesPerRepo; page++ {
				result, err := upstream.Commits(ctx, user.Login, repo, page, 50)
				if err != nil {
					activityAvailable = false
					break
				}
				if page == 1 && len(result.Commits) > 0 {
					heads[repo.ID] = result.Commits[0].SHA
				}
				if len(result.Commits) == 0 {
					complete = true
					break
				}
				unresolved += result.UnresolvedAuthor
				commits = append(commits, result.Commits...)
			}
			if !complete {
				activityComplete = false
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
		if activityAvailable {
			for _, repo := range selected {
				if repo.Empty {
					continue
				}
				head, err := upstream.Commits(ctx, user.Login, repo, 1, 1)
				if err != nil || len(head.Commits) == 0 || heads[repo.ID] != head.Commits[0].SHA {
					http.Error(w, "statistics unavailable", http.StatusServiceUnavailable)
					return
				}
			}
		}
		err = db.QueryRowContext(ctx, `SELECT stats_visible,badges_visible FROM profiles WHERE user_id=?`, user.ID).Scan(&visible, &badgesVisible)
		if errors.Is(err, sql.ErrNoRows) {
			badgesVisible = true
		}
		if (err == nil && !visible) || (err != nil && !errors.Is(err, sql.ErrNoRows)) {
			http.Error(w, "statistics unavailable", http.StatusServiceUnavailable)
			return
		}
		enabled, err = featureEnabled(ctx, db, "statistics")
		if err != nil || !enabled {
			http.NotFound(w, r)
			return
		}
		badgesEnabled, err := featureEnabled(ctx, db, "badges")
		if err != nil {
			http.Error(w, "statistics unavailable", http.StatusServiceUnavailable)
			return
		}
		var languageTotal int64
		for _, count := range totals {
			if count > math.MaxInt64-languageTotal {
				http.Error(w, "statistics unavailable", http.StatusServiceUnavailable)
				return
			}
			languageTotal += count
		}
		items, total := stats.Languages(totals)
		if items == nil {
			items = []stats.Language{}
		}
		calendar := map[string]any{"status": "unavailable"}
		weekly := map[string]any{"status": "unavailable"}
		overallStatus := "partial"
		commitCount := 0
		if activityAvailable {
			activity := stats.CalculateActivity(time.Now(), user.ID, commits)
			commitCount = activity.Total
			status := "ready"
			if !activityComplete || unresolved > 0 {
				status = "partial"
			}
			weeklyStatus := status
			if activity.MissingDiffStats > 0 {
				weeklyStatus = "partial"
			}
			if status == "ready" && weeklyStatus == "ready" && languagesComplete {
				overallStatus = "ready"
			}
			calendar = map[string]any{"status": status, "total": activity.Total, "days": activity.Days}
			weekly = map[string]any{"status": weeklyStatus, "weeks": activity.Weeks, "missing_commit_stats": activity.MissingDiffStats}
		}
		awards := []badges.Badge{}
		if badgesVisible && badgesEnabled {
			awards = badges.Evaluate(time.Now(), badges.Facts{
				RepositoriesComplete: true, RepositoryCount: len(first.Items),
				CommitsComplete: activityAvailable && activityComplete && unresolved == 0,
				CommitCount:     commitCount, LanguagesComplete: languagesComplete, Languages: totals,
				AccountCreated: user.Created,
			}, nil)
			if awards == nil {
				awards = []badges.Badge{}
			}
		}
		languageStatus := "ready"
		if !languagesComplete {
			languageStatus = "partial"
		}
		var languageData any = map[string]any{"status": languageStatus, "total_bytes": total, "items": items, "missing_repositories": languageMissing}
		if languageMissing > 0 && languageScanned == 0 {
			languageData = map[string]any{"status": "unavailable", "missing_repositories": languageMissing}
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"schema_version": 1,
			"status":         overallStatus,
			"scope":          "public_owned_default_branches",
			"languages":      languageData,
			"calendar":       calendar,
			"weekly":         weekly,
			"coverage":       map[string]any{"repositories_scanned": len(selected), "repositories_expected": len(first.Items), "history_complete": activityComplete && activityAvailable, "unresolved_authors": unresolved},
			"badges":         awards,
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
