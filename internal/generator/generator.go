// Package generator publishes statistics derived solely from anonymous Gitea
// API responses. It has no HTTP server and stores no repository credentials.
package generator

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	"gitea-plus/internal/config"
	"gitea-plus/internal/frontend"
	"gitea-plus/internal/gitea"
	"gitea-plus/internal/stats"
)

var generatedFile = regexp.MustCompile(`^u-[1-9][0-9]*\.json$`)

type result struct {
	SchemaVersion int            `json:"schema_version"`
	Status        string         `json:"status"`
	GeneratedAt   time.Time      `json:"generated_at"`
	Scope         string         `json:"scope"`
	Calendar      map[string]any `json:"calendar"`
	Languages     map[string]any `json:"languages"`
	Weekly        map[string]any `json:"weekly"`
	Coverage      map[string]int `json:"coverage"`
}

type collected struct {
	user  gitea.PublicUser
	repos []gitea.Repository
	heads map[int64]string
}

// Run removes old output first, then publishes only revalidated results. If
// discovery fails, the index remains absent instead of serving stale data.
func Run(ctx context.Context, cfg config.Config) error {
	dir, err := frontend.ManagedDir(cfg.Gitea.CustomDir)
	if err != nil {
		return err
	}
	lockPath := filepath.Join(dir, ".generate.lock")
	if info, err := os.Lstat(lockPath); err == nil && !info.Mode().IsRegular() {
		return errors.New("generation lock is not a regular file")
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	lock, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return err
	}
	defer lock.Close()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return errors.New("another generation is already running")
	}
	defer syscall.Flock(int(lock.Fd()), syscall.LOCK_UN)
	if err := clear(dir); err != nil {
		return fmt.Errorf("remove old statistics: %w", err)
	}
	client, err := gitea.NewPublicClient(cfg.Gitea.BaseURL)
	if err != nil {
		return err
	}
	users, err := client.Users(ctx)
	if err != nil {
		return fmt.Errorf("discover public users: %w", err)
	}
	var completed []collected
	var failures []error
	for _, discovered := range users {
		user, err := client.User(ctx, discovered.Login)
		if err != nil || user.ID != discovered.ID {
			failures = append(failures, fmt.Errorf("cannot verify user %d", discovered.ID))
			continue
		}
		data, sources, err := collect(ctx, client, user, cfg)
		if err != nil {
			failures = append(failures, fmt.Errorf("cannot collect user %d: %w", user.ID, err))
			continue
		}
		body, err := json.Marshal(data)
		if err == nil {
			err = frontend.AtomicWrite(filepath.Join(dir, "u-"+strconv.FormatInt(user.ID, 10)+".json"), body, 0644)
		}
		if err != nil {
			failures = append(failures, fmt.Errorf("cannot write user %d: %w", user.ID, err))
			continue
		}
		completed = append(completed, sources)
	}
	index := struct {
		Users map[string]string `json:"users"`
	}{Users: make(map[string]string)}
	for _, item := range completed {
		if err := verify(ctx, client, item); err != nil {
			path := filepath.Join(dir, "u-"+strconv.FormatInt(item.user.ID, 10)+".json")
			if removeErr := os.Remove(path); removeErr != nil && !errors.Is(removeErr, os.ErrNotExist) {
				return fmt.Errorf("cannot remove unverified output: %w", removeErr)
			}
			failures = append(failures, fmt.Errorf("visibility changed or unavailable for user %d", item.user.ID))
			continue
		}
		index.Users[strings.ToLower(item.user.Login)] = strconv.FormatInt(item.user.ID, 10)
	}
	body, err := json.Marshal(index)
	if err != nil {
		return err
	}
	if err := frontend.AtomicWrite(filepath.Join(dir, "index.json"), body, 0644); err != nil {
		return err
	}
	return errors.Join(failures...)
}

func clear(dir string) error {
	// Remove the index first so pages stop referring to old files immediately.
	if err := os.Remove(filepath.Join(dir, "index.json")); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if generatedFile.MatchString(entry.Name()) {
			if entry.IsDir() {
				return fmt.Errorf("generated file path is a directory: %s", entry.Name())
			}
			if err := os.Remove(filepath.Join(dir, entry.Name())); err != nil {
				return err
			}
		}
	}
	return nil
}

func collect(ctx context.Context, client *gitea.Client, user gitea.PublicUser, cfg config.Config) (result, collected, error) {
	listing, err := client.Repositories(ctx, user)
	if err != nil || !listing.Complete {
		return result{}, collected{}, errors.New("repository discovery unavailable")
	}
	emails := []string{user.Email}
	aliases := []string{user.Login}
	for _, entry := range cfg.Attribution {
		if strings.EqualFold(entry.Login, user.Login) {
			emails = append(emails, entry.Emails...)
			aliases = append(aliases, entry.Aliases...)
		}
	}
	var commits []stats.Commit
	totals := make(map[string]int64)
	heads := make(map[int64]string)
	unresolved, missingLanguages := 0, 0
	for _, repo := range listing.Items {
		if repo.Empty {
			continue
		}
		languages, err := client.Languages(ctx, user.Login, repo)
		if err != nil {
			missingLanguages++
		} else {
			for name, count := range languages {
				if count > math.MaxInt64-totals[name] {
					return result{}, collected{}, errors.New("language total overflow")
				}
				totals[name] += count
			}
		}
		seen := make(map[string]bool)
		for page := 1; ; page++ {
			batch, err := client.Commits(ctx, user.Login, repo, page, 50)
			if err != nil {
				return result{}, collected{}, errors.New("commit history unavailable")
			}
			if len(batch.Commits) == 0 {
				break
			}
			if page == 1 {
				heads[repo.ID] = batch.Commits[0].SHA
			}
			for _, commit := range batch.Commits {
				if seen[commit.SHA] {
					return result{}, collected{}, errors.New("commit pagination repeated an item")
				}
				seen[commit.SHA] = true
				if commit.AuthorID == 0 {
					if matches(commit.AuthorEmail, emails) || matches(commit.AuthorName, aliases) {
						commit.AuthorID = user.ID
					} else {
						unresolved++
					}
				}
				commit.AuthorEmail, commit.AuthorName = "", ""
				commits = append(commits, commit)
			}
		}
		if heads[repo.ID] == "" {
			return result{}, collected{}, errors.New("nonempty repository has no commits")
		}
	}
	activity := stats.CalculateActivity(time.Now(), user.ID, commits)
	items, total := stats.Languages(totals)
	if items == nil {
		items = []stats.Language{}
	}
	status := "ready"
	if unresolved > 0 || missingLanguages > 0 || activity.MissingDiffStats > 0 {
		status = "partial"
	}
	languageStatus := "ready"
	if missingLanguages > 0 {
		languageStatus = "partial"
	}
	data := result{
		SchemaVersion: 1, Status: status, GeneratedAt: time.Now().UTC(), Scope: "public_owned_default_branches",
		Calendar:  map[string]any{"status": status, "total": activity.Total, "days": activity.Days},
		Languages: map[string]any{"status": languageStatus, "total_bytes": total, "items": items},
		Weekly:    map[string]any{"status": status, "weeks": activity.Weeks, "missing_commit_stats": activity.MissingDiffStats},
		Coverage:  map[string]int{"repositories_scanned": len(listing.Items), "repositories_expected": len(listing.Items), "unresolved_authors": unresolved, "missing_languages": missingLanguages},
	}
	return data, collected{user: user, repos: listing.Items, heads: heads}, nil
}

func matches(value string, candidates []string) bool {
	value = strings.TrimSpace(value)
	if value == "" {
		return false
	}
	for _, candidate := range candidates {
		if candidate = strings.TrimSpace(candidate); candidate != "" && strings.EqualFold(value, candidate) {
			return true
		}
	}
	return false
}

func verify(ctx context.Context, client *gitea.Client, sources collected) error {
	current, err := client.User(ctx, sources.user.Login)
	if err != nil || current.ID != sources.user.ID || !strings.EqualFold(current.Email, sources.user.Email) {
		return errors.New("user no longer verifiable")
	}
	repos, err := client.Repositories(ctx, current)
	if err != nil || !repos.Complete || !sameRepos(sources.repos, repos.Items) {
		return errors.New("repositories no longer verifiable")
	}
	for _, repo := range repos.Items {
		if repo.Empty {
			continue
		}
		head, err := client.Commits(ctx, current.Login, repo, 1, 1)
		if err != nil || len(head.Commits) == 0 || head.Commits[0].SHA != sources.heads[repo.ID] {
			return errors.New("repository history changed")
		}
	}
	return nil
}

func sameRepos(a, b []gitea.Repository) bool {
	if len(a) != len(b) {
		return false
	}
	sort.Slice(a, func(i, j int) bool { return a[i].ID < a[j].ID })
	sort.Slice(b, func(i, j int) bool { return b[i].ID < b[j].ID })
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
