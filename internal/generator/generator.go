package generator

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"gitea-plus/internal/config"
	"gitea-plus/internal/frontend"
	"gitea-plus/internal/gitea"
	"gitea-plus/internal/stats"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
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
type provenance struct {
	Login  string
	Repos  []gitea.Repository
	Digest [32]byte
}

func fileFor(dir string, id int64) string {
	return filepath.Join(dir, "u-"+strconv.FormatInt(id, 10)+".json")
}
func remove(path string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}
func clear(dir string) error {
	if e := remove(filepath.Join(dir, "index.json")); e != nil {
		return e
	}
	entries, e := os.ReadDir(dir)
	if e != nil {
		return e
	}
	for _, entry := range entries {
		if generatedFile.MatchString(entry.Name()) {
			if entry.IsDir() {
				return errors.New("generated path is a directory")
			}
			if e = remove(filepath.Join(dir, entry.Name())); e != nil {
				return e
			}
		}
	}
	return nil
}
func filtered(cfg config.Config, login string, repos []gitea.Repository) []gitea.Repository {
	out := make([]gitea.Repository, 0, len(repos))
	for _, r := range repos {
		if !matches(login+"/"+r.Name, cfg.Gitea.ExcludeRepositories) {
			out = append(out, r)
		}
	}
	return out
}
func list(ctx context.Context, client *gitea.Client, cfg config.Config, user gitea.PublicUser) ([]gitea.Repository, error) {
	r, e := client.Repositories(ctx, user)
	if e != nil || !r.Complete {
		return nil, errors.New("repository discovery unavailable")
	}
	return filtered(cfg, user.Login, r.Items), nil
}
func manifestPath() string {
	d := os.Getenv("STATE_DIRECTORY")
	if !filepath.IsAbs(d) || strings.Contains(d, ":") {
		return ""
	}
	return filepath.Join(d, "sources-v1.json")
}
func loadManifest() map[int64]provenance {
	m := map[int64]provenance{}
	if p := manifestPath(); p != "" {
		if f, e := os.Open(p); e == nil {
			if json.NewDecoder(f).Decode(&m) != nil {
				m = map[int64]provenance{}
			}
			f.Close()
		}
	}
	return m
}
func saveManifest(m map[int64]provenance) error {
	p := manifestPath()
	if p == "" {
		return nil
	}
	f, e := os.CreateTemp(filepath.Dir(p), "sources-*.tmp")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	e = json.NewEncoder(f).Encode(m)
	ce := f.Close()
	if e != nil {
		return e
	}
	if ce != nil {
		return ce
	}
	return os.Rename(f.Name(), p)
}

// Keep previously published results while their sources remain anonymously
// visible. Never publish newly collected data until its sources are checked.
// Unknown or unprovable visibility fails closed, even during an outage.
func Run(ctx context.Context, cfg config.Config) error {
	dir, e := frontend.ManagedDir(cfg.Gitea.CustomDir)
	if e != nil {
		return e
	}
	lp := filepath.Join(dir, ".generate.lock")
	if info, e := os.Lstat(lp); e == nil && !info.Mode().IsRegular() {
		return errors.New("generation lock is not a regular file")
	} else if e != nil && !errors.Is(e, os.ErrNotExist) {
		return e
	}
	lock, e := os.OpenFile(lp, os.O_CREATE|os.O_RDWR, 0600)
	if e != nil {
		return e
	}
	defer lock.Close()
	if e = syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); e != nil {
		return errors.New("another generation is already running")
	}
	defer syscall.Flock(int(lock.Fd()), syscall.LOCK_UN)
	client, e := gitea.NewPublicClient(cfg.Gitea.BaseURL)
	if e != nil {
		return e
	}
	users, e := client.Users(ctx)
	if e != nil {
		return errors.Join(fmt.Errorf("discover public users: %w", e), clear(dir))
	}
	previous := loadManifest()
	next := map[int64]provenance{}
	index := struct {
		Users map[string]string `json:"users"`
	}{map[string]string{}}
	var failures []error
	type task struct {
		user  gitea.PublicUser
		repos []gitea.Repository
	}
	var tasks []task
	// Revalidate all old sources before potentially lengthy history collection.
	for _, d := range users {
		u, e := client.User(ctx, d.Login)
		if e != nil || u.ID != d.ID {
			failures = append(failures, fmt.Errorf("cannot verify user %d", d.ID))
			continue
		}
		repos, e := list(ctx, client, cfg, u)
		if e != nil {
			failures = append(failures, fmt.Errorf("cannot list user %d: %w", u.ID, e))
			continue
		}
		tasks = append(tasks, task{u, repos})
		if p, ok := previous[u.ID]; ok && strings.EqualFold(p.Login, u.Login) && sameRepos(p.Repos, repos) {
			if info, e := os.Lstat(fileFor(dir, u.ID)); e == nil && info.Mode().IsRegular() {
				body, readErr := os.ReadFile(fileFor(dir, u.ID))
				if readErr != nil || sha256.Sum256(body) != p.Digest {
					continue
				}
				next[u.ID] = p
				index.Users[strings.ToLower(u.Login)] = strconv.FormatInt(u.ID, 10)
			}
		}
	}
	entries, e := os.ReadDir(dir)
	if e != nil {
		return e
	}
	for _, entry := range entries {
		if generatedFile.MatchString(entry.Name()) {
			id, _ := strconv.ParseInt(strings.TrimSuffix(strings.TrimPrefix(entry.Name(), "u-"), ".json"), 10, 64)
			if _, ok := next[id]; !ok {
				if e := remove(filepath.Join(dir, entry.Name())); e != nil {
					return e
				}
			}
		}
	}
	publishIndex := func() error {
		body, e := json.Marshal(index)
		if e != nil {
			return e
		}
		return frontend.AtomicWrite(filepath.Join(dir, "index.json"), body, 0644)
	}
	if e = publishIndex(); e != nil {
		return e
	}
	cache := newCache()
	now := time.Now().UTC()
	for _, t := range tasks {
		if ctx.Err() != nil {
			failures = append(failures, ctx.Err())
			break
		}
		data, sources, e := collectWith(ctx, client, cfg, t.user, t.repos, cache, now)
		if e == nil {
			e = verifyWith(ctx, client, cfg, sources)
		}
		// A normal history update isn't a privacy failure. If collection fails,
		// retain an old snapshot only when its exact eligible source set is public.
		if e != nil {
			failures = append(failures, fmt.Errorf("user %d: %w", t.user.ID, e))
			old, ok := next[t.user.ID]
			current, ue := client.User(ctx, t.user.Login)
			var repos []gitea.Repository
			var re error
			if ue == nil && current.ID == t.user.ID {
				repos, re = list(ctx, client, cfg, current)
			} else {
				re = errors.New("user unavailable")
			}
			if !ok || re != nil || !sameRepos(old.Repos, repos) {
				if e := remove(fileFor(dir, t.user.ID)); e != nil {
					return e
				}
				delete(next, t.user.ID)
				delete(index.Users, strings.ToLower(t.user.Login))
			}
			continue
		}
		body, e := json.Marshal(data)
		if e == nil {
			e = frontend.AtomicWrite(fileFor(dir, t.user.ID), body, 0644)
		}
		if e != nil {
			failures = append(failures, e)
			continue
		}
		next[t.user.ID] = provenance{t.user.Login, sources.repos, sha256.Sum256(body)}
		index.Users[strings.ToLower(t.user.Login)] = strconv.FormatInt(t.user.ID, 10)
	}
	// Recheck even previously retained snapshots, including ones whose sources
	// changed while another user's history was being collected.
	for id, p := range next {
		u, e := client.User(ctx, p.Login)
		var r []gitea.Repository
		if e == nil && u.ID == id {
			r, e = list(ctx, client, cfg, u)
		} else {
			e = errors.New("user unavailable")
		}
		if e != nil || !sameRepos(p.Repos, r) {
			if e := remove(fileFor(dir, id)); e != nil {
				return e
			}
			delete(next, id)
			delete(index.Users, strings.ToLower(p.Login))
			failures = append(failures, fmt.Errorf("visibility could not be revalidated for user %d", id))
		}
	}
	if e = publishIndex(); e != nil {
		return e
	}
	if e = saveManifest(next); e != nil {
		failures = append(failures, e)
	}
	if e = cache.save(); e != nil {
		failures = append(failures, e)
	}
	return errors.Join(failures...)
}
func collect(ctx context.Context, client *gitea.Client, user gitea.PublicUser) (result, collected, error) {
	var cfg config.Config
	repos, e := list(ctx, client, cfg, user)
	if e != nil {
		return result{}, collected{}, e
	}
	return collectWith(ctx, client, cfg, user, repos, newCache(), time.Now().UTC())
}
func collectWith(ctx context.Context, client *gitea.Client, cfg config.Config, user gitea.PublicUser, repos []gitea.Repository, cache *scanCache, now time.Time) (result, collected, error) {
	var commits []stats.Commit
	totals := map[string]int64{}
	heads := map[int64]string{}
	missingLanguages, missingHistory := 0, 0
	for _, repo := range repos {
		if repo.Empty {
			continue
		}
		head, e := client.Head(ctx, user.Login, repo)
		if e != nil {
			return result{}, collected{}, e
		}
		heads[repo.ID] = head
		languages, e := client.Languages(ctx, user.Login, repo)
		if e != nil {
			missingLanguages++
		} else {
			for name, count := range languages {
				if count < 0 || count > math.MaxInt64-totals[name] {
					return result{}, collected{}, errors.New("language total overflow")
				}
				totals[name] += count
			}
		}
		if cfg.Gitea.RepositoryRoot != "" {
			facts, e := cache.scan(ctx, client, cfg.Gitea.RepositoryRoot, user, repo, head, now)
			if e != nil {
				fmt.Fprintf(os.Stderr, "gitea-plus: history unavailable for repository %d: %v\n", repo.ID, e)
				missingHistory++
				continue
			}
			commits = append(commits, facts...)
			continue
		}
		// Kept for library callers and original API-based tests. Loaded production
		// configurations always use local Git and never this expensive path.
		seen := map[string]bool{}
		for page := 1; ; page++ {
			batch, e := client.Commits(ctx, user.Login, repo, page, 50)
			if e != nil {
				return result{}, collected{}, e
			}
			if len(batch.Commits) == 0 {
				break
			}
			for _, c := range batch.Commits {
				if seen[c.SHA] {
					return result{}, collected{}, errors.New("repeated commit")
				}
				seen[c.SHA] = true
				if c.AuthorID == 0 && (matches(c.AuthorEmail, []string{user.Email}) || matches(c.AuthorName, []string{user.Login, user.FullName})) {
					c.AuthorID = user.ID
				}
				if c.AuthorID == user.ID {
					c.AuthorEmail, c.AuthorName = "", ""
					commits = append(commits, c)
				}
			}
		}
	}
	activity := stats.CalculateActivity(now, user.ID, commits)
	items, total := stats.Languages(totals)
	if items == nil {
		items = []stats.Language{}
	}
	calendarStatus, languageStatus, weeklyStatus := "ready", "ready", "ready"
	if missingHistory > 0 {
		calendarStatus, weeklyStatus = "partial", "partial"
	}
	if missingLanguages > 0 {
		languageStatus = "partial"
	}
	if activity.MissingDiffStats > 0 {
		weeklyStatus = "partial"
	}
	status := "ready"
	if calendarStatus != "ready" || languageStatus != "ready" || weeklyStatus != "ready" {
		status = "partial"
	}
	return result{SchemaVersion: 1, Status: status, GeneratedAt: now, Scope: "public_owned_default_branches", Calendar: map[string]any{"status": calendarStatus, "total": activity.Total, "days": activity.Days}, Languages: map[string]any{"status": languageStatus, "total_bytes": total, "items": items}, Weekly: map[string]any{"status": weeklyStatus, "weeks": activity.Weeks, "missing_commit_stats": activity.MissingDiffStats}, Coverage: map[string]int{"repositories_scanned": len(repos) - missingHistory, "missing_history": missingHistory, "repositories_expected": len(repos), "missing_languages": missingLanguages}}, collected{user, repos, heads}, nil
}
func matches(value string, candidates []string) bool {
	value = strings.TrimSpace(value)
	if value == "" {
		return false
	}
	for _, v := range candidates {
		if strings.EqualFold(value, strings.TrimSpace(v)) {
			return true
		}
	}
	return false
}
func verify(ctx context.Context, client *gitea.Client, s collected) error {
	var cfg config.Config
	return verifyWith(ctx, client, cfg, s)
}
func verifyWith(ctx context.Context, client *gitea.Client, cfg config.Config, s collected) error {
	u, e := client.User(ctx, s.user.Login)
	if e != nil || u.ID != s.user.ID || !strings.EqualFold(u.Email, s.user.Email) || u.FullName != s.user.FullName {
		return errors.New("user no longer verifiable")
	}
	r, e := list(ctx, client, cfg, u)
	if e != nil || !sameRepos(s.repos, r) {
		return errors.New("repository visibility or source set changed")
	}
	for _, repo := range r {
		if repo.Empty {
			continue
		}
		head, e := client.Head(ctx, u.Login, repo)
		if e != nil || head != s.heads[repo.ID] {
			return errors.New("repository head changed; retry next refresh")
		}
	}
	return nil
}
func sameRepos(a, b []gitea.Repository) bool {
	if len(a) != len(b) {
		return false
	}
	a = append([]gitea.Repository(nil), a...)
	b = append([]gitea.Repository(nil), b...)
	sort.Slice(a, func(i, j int) bool { return a[i].ID < a[j].ID })
	sort.Slice(b, func(i, j int) bool { return b[i].ID < b[j].ID })
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
