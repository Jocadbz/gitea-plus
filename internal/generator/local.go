package generator

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"gitea-plus/internal/gitea"
	"gitea-plus/internal/stats"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var objectID = regexp.MustCompile(`^(?:[0-9a-f]{40}|[0-9a-f]{64})$`)

type diffCount struct{ Add, Del int64 }
type scanCache struct {
	old, used  map[string]diffCount
	identities map[string]int64
	path       string
}

func newCache() *scanCache {
	c := &scanCache{old: map[string]diffCount{}, used: map[string]diffCount{}, identities: map[string]int64{}}
	// systemd StateDirectory is deliberately outside the web root. Manual runs
	// without STATE_DIRECTORY work without persistent cache.
	if dir := os.Getenv("STATE_DIRECTORY"); dir != "" && filepath.IsAbs(dir) && !strings.Contains(dir, ":") {
		c.path = filepath.Join(dir, "diff-v1.json")
		if f, e := os.Open(c.path); e == nil {
			_ = json.NewDecoder(io.LimitReader(f, 64<<20)).Decode(&c.old)
			f.Close()
		}
	}
	return c
}
func (c *scanCache) save() error {
	if c.path == "" {
		return nil
	}
	f, e := os.CreateTemp(filepath.Dir(c.path), "diff-*.tmp")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	e = json.NewEncoder(f).Encode(c.used)
	closeErr := f.Close()
	if e != nil {
		return e
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), c.path)
}
func localRepo(root, login, name string) (string, error) {
	if root == "" {
		return "", errors.New("repository root not configured")
	}
	for _, s := range []string{login, name} {
		if s == "" || s == "." || s == ".." || strings.ContainsAny(s, "/\\\x00") {
			return "", errors.New("invalid repository name")
		}
	}
	base, e := filepath.EvalSymlinks(root)
	if e != nil {
		return "", e
	}
	p, e := filepath.EvalSymlinks(filepath.Join(base, strings.ToLower(login), strings.ToLower(name)+".git"))
	if e != nil {
		return "", e
	}
	rel, e := filepath.Rel(base, p)
	if e != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", errors.New("repository escapes configured root")
	}
	return p, nil
}
func gitCommand(ctx context.Context, path string, args ...string) *exec.Cmd {
	prefix := []string{"--no-replace-objects", "--git-dir=" + path, "-c", "core.hooksPath=/dev/null", "-c", "core.attributesFile=/dev/null", "-c", "core.quotePath=true"}
	cmd := exec.CommandContext(ctx, "git", append(prefix, args...)...)
	cmd.Env = []string{"PATH=/usr/bin:/bin", "HOME=/nonexistent", "LC_ALL=C", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null", "GIT_OPTIONAL_LOCKS=0", "GIT_TERMINAL_PROMPT=0", "GIT_NO_LAZY_FETCH=1"}
	return cmd
}
func (c *scanCache) diff(ctx context.Context, path, sha string) (diffCount, error) {
	if v, ok := c.used[sha]; ok {
		return v, nil
	}
	if v, ok := c.old[sha]; ok && v.Add >= 0 && v.Del >= 0 {
		c.used[sha] = v
		return v, nil
	}
	out, e := gitCommand(ctx, path, "diff-tree", "--root", "--no-commit-id", "-r", "--numstat", "--no-renames", "--no-ext-diff", "--no-textconv", sha, "--").Output()
	if e != nil {
		return diffCount{}, e
	}
	var v diffCount
	for _, line := range bytes.Split(out, []byte{'\n'}) {
		if len(line) == 0 {
			continue
		}
		f := bytes.SplitN(line, []byte{'\t'}, 3)
		if len(f) != 3 {
			return v, errors.New("invalid numstat")
		}
		if string(f[0]) == "-" && string(f[1]) == "-" {
			continue
		}
		a, e := strconv.ParseInt(string(f[0]), 10, 64)
		if e != nil || a < 0 {
			return v, errors.New("invalid additions")
		}
		d, e := strconv.ParseInt(string(f[1]), 10, 64)
		if e != nil || d < 0 {
			return v, errors.New("invalid deletions")
		}
		v.Add += a
		v.Del += d
	}
	c.used[sha] = v
	return v, nil
}

// Scan the pinned public tip, not local refs (which may include private or
// unpublished branches). Traverse metadata only; compute diffs for matched
// non-merge commits in the date window, and cache immutable diff totals.
func (c *scanCache) scan(ctx context.Context, client *gitea.Client, root string, user gitea.PublicUser, repo gitea.Repository, head string, now time.Time) ([]stats.Commit, error) {
	if !objectID.MatchString(head) {
		return nil, errors.New("invalid public head SHA")
	}
	path, e := localRepo(root, user.Login, repo.Name)
	if e != nil {
		return nil, e
	}
	shallow, e := gitCommand(ctx, path, "rev-parse", "--is-shallow-repository").Output()
	if e != nil {
		return nil, e
	}
	if strings.TrimSpace(string(shallow)) != "false" {
		return nil, errors.New("shallow repository history; unshallow before collecting")
	}
	start := now.UTC().Truncate(24*time.Hour).AddDate(0, 0, -364)
	cmd := gitCommand(ctx, path, "log", "--format=%H%x00%at%x00%ae%x00%an%x00%P", "-z", head, "--")
	pipe, e := cmd.StdoutPipe()
	if e != nil {
		return nil, e
	}
	if e = cmd.Start(); e != nil {
		return nil, e
	}
	// Read NUL-separated metadata, not messages or file names. Do not use Git's
	// --since cutoff: it filters committer dates, not the displayed author dates.
	reader := bufio.NewReader(pipe)
	var commits []stats.Commit
	read := func() (string, error) {
		v, e := reader.ReadString(0)
		if e != nil {
			return "", e
		}
		return strings.TrimSuffix(v, "\x00"), nil
	}
	for {
		sha, e := read()
		if e == io.EOF {
			break
		}
		if e != nil {
			cmd.Process.Kill()
			cmd.Wait()
			return nil, e
		}
		fields := make([]string, 4)
		for i := range fields {
			fields[i], e = read()
			if e != nil {
				cmd.Process.Kill()
				cmd.Wait()
				return nil, errors.New("truncated git log")
			}
		}
		stamp, e := strconv.ParseInt(fields[0], 10, 64)
		if e != nil || !objectID.MatchString(sha) {
			cmd.Process.Kill()
			cmd.Wait()
			return nil, errors.New("invalid git log")
		}
		date := time.Unix(stamp, 0).UTC()
		if date.Before(start) || date.After(now) {
			continue
		}
		email, name := fields[1], fields[2]
		key := strings.ToLower(strings.TrimSpace(email))
		if key == "" {
			key = "sha:" + sha
		}
		id, ok := c.identities[key]
		if !ok {
			id, e = client.LinkedAuthor(ctx, user.Login, repo, sha)
			if e != nil {
				cmd.Process.Kill()
				cmd.Wait()
				return nil, fmt.Errorf("resolve public author: %w", e)
			}
			c.identities[key] = id
		}
		if id != user.ID && !(id == 0 && (matches(email, []string{user.Email}) || matches(name, []string{user.Login, user.FullName}))) {
			continue
		}
		parents := len(strings.Fields(fields[3]))
		fact := stats.Commit{SHA: sha, AuthorID: user.ID, AuthoredAt: date, Parents: &parents}
		if parents <= 1 {
			if d, e := c.diff(ctx, path, sha); e == nil {
				fact.Additions = &d.Add
				fact.Deletions = &d.Del
			} else {
				fmt.Fprintf(os.Stderr, "gitea-plus: diff unavailable for repository %d, commit %s\n", repo.ID, sha)
			}
		}
		commits = append(commits, fact)
	}
	if e := cmd.Wait(); e != nil {
		return nil, e
	}
	return commits, nil
}
