package generator

import (
	"context"
	"fmt"
	"gitea-plus/internal/gitea"
	"gitea-plus/internal/stats"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLocalScan(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	work := t.TempDir()
	now := time.Now().UTC().Truncate(time.Second)
	run := func(dir string, env []string, args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), env...)
		b, e := cmd.CombinedOutput()
		if e != nil {
			t.Fatalf("git %v: %v %s", args, e, b)
		}
		return strings.TrimSpace(string(b))
	}
	run(work, nil, "init", "-b", "main")
	run(work, nil, "config", "user.name", "Alice")
	run(work, nil, "config", "user.email", "alice@other.example")
	commit := func(content, email string, date time.Time) {
		t.Helper()
		if e := os.WriteFile(filepath.Join(work, "a.txt"), []byte(content), 0644); e != nil {
			t.Fatal(e)
		}
		run(work, nil, "add", "a.txt")
		run(work, []string{"GIT_AUTHOR_EMAIL=" + email, "GIT_AUTHOR_DATE=" + date.Format(time.RFC3339), "GIT_COMMITTER_DATE=" + date.Format(time.RFC3339)}, "commit", "-m", "test")
	}
	commit("old\n", "alice@other.example", now.AddDate(-2, 0, 0))
	commit("old\nforeign\n", "foreign@example", now.Add(-time.Hour))
	foreign := run(work, nil, "rev-parse", "HEAD")
	commit("old\nforeign\nnew\n", "alice@other.example", now.Add(-time.Minute))
	head := run(work, nil, "rev-parse", "HEAD")
	if e := os.MkdirAll(filepath.Join(root, "alice"), 0755); e != nil {
		t.Fatal(e)
	}
	run(work, nil, "clone", "--bare", work, filepath.Join(root, "alice", "repo.git"))
	// Gitea resolves the secondary address even though the account's primary
	// address differs. The other author shares Alice's display name deliberately.
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		sha := filepath.Base(r.URL.Path)
		id := 1
		if sha == foreign {
			id = 2
		}
		fmt.Fprintf(w, `{"sha":%q,"author":{"id":%d}}`, sha, id)
	}))
	defer server.Close()
	client, e := gitea.NewPublicClient(server.URL)
	if e != nil {
		t.Fatal(e)
	}
	t.Setenv("STATE_DIRECTORY", t.TempDir())
	cache := newCache()
	user := gitea.PublicUser{ID: 1, Login: "Alice", Email: "primary@example", FullName: "Alice"}
	repo := gitea.Repository{ID: 9, Name: "Repo", DefaultBranch: "main"}
	facts, e := cache.scan(ctx, client, root, user, repo, head, now)
	if e != nil {
		t.Fatal(e)
	}
	if len(facts) != 1 || facts[0].SHA != head || *facts[0].Additions != 1 || *facts[0].Deletions != 0 || requests != 2 {
		t.Fatalf("unexpected facts: %+v requests=%d", facts, requests)
	}
	result := stats.CalculateActivity(now, 1, facts)
	if result.Total != 1 || result.MissingDiffStats != 0 {
		t.Fatalf("bad result %+v", result)
	}
	if e := cache.save(); e != nil {
		t.Fatal(e)
	}
	again := newCache()
	if again.old[head].Add != 1 {
		t.Fatal("cache missing")
	}
	if _, e := localRepo(root, "..", "repo"); e == nil {
		t.Fatal("accepted path traversal")
	}
}
