package web

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"strings"
	"time"

	"gitea-plus/internal/auth"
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
		var alias sql.NullString
		err = db.QueryRowContext(ctx, `SELECT stats_visible,author_alias FROM profiles WHERE user_id=?`, user.ID).Scan(&visible, &alias)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			http.Error(w, "unavailable", http.StatusServiceUnavailable)
			return
		}
		if err == nil && !visible {
			http.NotFound(w, r)
			return
		}
		emailHashes := make(map[string]struct{})
		if len(options.EmailKey) == 32 {
			rows, err := db.QueryContext(ctx, `SELECT email_hash FROM author_email_hashes WHERE user_id=?`, user.ID)
			if err != nil {
				http.Error(w, "statistics unavailable", http.StatusServiceUnavailable)
				return
			}
			for rows.Next() {
				var hash []byte
				if err := rows.Scan(&hash); err != nil {
					rows.Close()
					http.Error(w, "statistics unavailable", http.StatusServiceUnavailable)
					return
				}
				emailHashes[string(hash)] = struct{}{}
			}
			if err := rows.Err(); err != nil {
				rows.Close()
				http.Error(w, "statistics unavailable", http.StatusServiceUnavailable)
				return
			}
			rows.Close()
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
		emailMatched := 0
		nameMatched := 0
		for _, repo := range selected {
			if repo.Empty {
				continue
			}
			head, err := upstream.Commits(ctx, user.Login, repo, 1, 1)
			if err != nil || len(head.Commits) == 0 {
				activityAvailable = false
				languagesComplete = false
				languageMissing++
				continue
			}
			heads[repo.ID] = head.Commits[0].SHA
			cached, ok := options.repos.get(repo.ID, user.ID, repo.DefaultBranch, heads[repo.ID], options.MaxPagesPerRepo)
			if !ok {
				cached = cachedRepo{ownerID: user.ID, branch: repo.DefaultBranch, head: heads[repo.ID], maxPages: options.MaxPagesPerRepo, created: time.Now()}
				cached.languages, err = upstream.Languages(ctx, user.Login, repo)
				cached.languageError = err != nil
				for page := 1; page <= options.MaxPagesPerRepo; page++ {
					result, err := upstream.Commits(ctx, user.Login, repo, page, 50)
					if err != nil {
						activityAvailable = false
						break
					}
					if page == 1 && (len(result.Commits) == 0 || result.Commits[0].SHA != cached.head) {
						activityAvailable = false
						break
					}
					if len(result.Commits) == 0 {
						cached.complete = true
						break
					}
					cached.unresolved += result.UnresolvedAuthor
					for i := range result.Commits {
						result.Commits[i].AuthorEmailHash = auth.EmailHash(options.EmailKey, result.Commits[i].AuthorEmail)
						result.Commits[i].AuthorEmail = ""
					}
					cached.commits = append(cached.commits, result.Commits...)
				}
				if cached.complete && !cached.languageError {
					options.repos.put(repo.ID, cached)
				}
			}
			if cached.languageError {
				languagesComplete = false
				languageMissing++
			} else {
				languageScanned++
				for name, count := range cached.languages {
					if count > math.MaxInt64-totals[name] {
						http.Error(w, "statistics unavailable", http.StatusServiceUnavailable)
						return
					}
					totals[name] += count
				}
			}
			repoCommits := append([]stats.Commit(nil), cached.commits...)
			matched := 0
			publicHash := auth.EmailHash(options.EmailKey, user.Email)
			for i := range repoCommits {
				commit := &repoCommits[i]
				_, saved := emailHashes[string(commit.AuthorEmailHash)]
				publicMatch := len(commit.AuthorEmailHash) > 0 && len(publicHash) > 0 && string(commit.AuthorEmailHash) == string(publicHash)
				if commit.AuthorID == 0 && (publicMatch || saved) {
					commit.AuthorID = user.ID
					emailMatched++
					matched++
				} else if commit.AuthorID == 0 && strings.TrimSpace(commit.AuthorName) != "" &&
					(strings.EqualFold(strings.TrimSpace(commit.AuthorName), user.Login) ||
						(alias.Valid && strings.EqualFold(strings.TrimSpace(commit.AuthorName), alias.String))) {
					commit.AuthorID = user.ID
					nameMatched++
					matched++
				}
				commit.AuthorEmailHash = nil
				commit.AuthorName = ""
			}
			unresolved += cached.unresolved - matched
			commits = append(commits, repoCommits...)
			if !cached.complete {
				activityComplete = false
			}
		}
		// A second anonymous check prevents publishing a result after a known
		// visibility, ownership, or default-branch change during collection.
		again, err := upstream.User(ctx, user.Login)
		if err != nil || again.ID != user.ID || !strings.EqualFold(strings.TrimSpace(again.Email), strings.TrimSpace(user.Email)) {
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
		originalAlias := alias
		err = db.QueryRowContext(ctx, `SELECT stats_visible,author_alias FROM profiles WHERE user_id=?`, user.ID).Scan(&visible, &alias)
		if (err == nil && (!visible || alias != originalAlias)) || (err != nil && !errors.Is(err, sql.ErrNoRows)) {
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
		if activityAvailable {
			activity := stats.CalculateActivity(time.Now(), user.ID, commits)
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
			"coverage":       map[string]any{"repositories_scanned": len(selected), "repositories_expected": len(first.Items), "history_complete": activityComplete && activityAvailable, "unresolved_authors": unresolved, "email_matched_commits": emailMatched, "name_matched_commits": nameMatched, "attribution": "linked_account_then_email_then_name"},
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
