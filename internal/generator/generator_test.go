package generator

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"gitea-plus/internal/config"
	"gitea-plus/internal/frontend"
)

func TestGenerateAndRemovePrivateSources(t *testing.T) {
	var private atomic.Bool
	var changeDuringScan atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/users/search":
			if r.URL.Query().Get("page") == "1" {
				_, _ = w.Write([]byte(`{"ok":true,"data":[{"id":1,"login":"alice","type":"User","visibility":"public"}]}`))
			} else {
				_, _ = w.Write([]byte(`{"ok":true,"data":[]}`))
			}
		case "/api/v1/users/alice":
			_, _ = w.Write([]byte(`{"id":1,"login":"alice","type":"User","visibility":"public","email":"private@example.test","full_name":"Alice Example"}`))
		case "/api/v1/users/alice/repos":
			if r.URL.Query().Get("page") != "1" || private.Load() {
				_, _ = w.Write([]byte(`[]`))
			} else {
				_, _ = w.Write([]byte(`[{"id":2,"name":"repo","owner":{"id":1},"private":false,"internal":false,"fork":false,"mirror":false,"empty":false,"default_branch":"main"}]`))
			}
		case "/api/v1/repos/alice/repo/languages":
			_, _ = w.Write([]byte(`{"Go":100}`))
		case "/api/v1/repos/alice/repo/commits":
			if r.URL.Query().Get("page") != "1" {
				if changeDuringScan.Load() {
					private.Store(true)
				}
				_, _ = w.Write([]byte(`[]`))
			} else {
				date := time.Now().UTC().Format(time.RFC3339)
				first := `{"sha":"abc","author":null,"commit":{"author":{"date":"` + date + `","email":"private@example.test","name":"Alice Example"}},"parents":[],"stats":{"additions":3,"deletions":1}}`
				if r.URL.Query().Get("limit") == "1" {
					_, _ = w.Write([]byte("[" + first + "]"))
				} else {
					other := `{"sha":"other","author":{"id":2},"commit":{"author":{"date":"` + date + `","email":"private@example.test","name":"Alice"}},"parents":[],"stats":{"additions":9,"deletions":9}}`
					_, _ = w.Write([]byte("[" + first + "," + other + "]"))
				}
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	var cfg config.Config
	cfg.Gitea.BaseURL = server.URL
	cfg.Gitea.CustomDir = t.TempDir()
	dir, err := frontend.ManagedDir(cfg.Gitea.CustomDir)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "u-99.json"), []byte("stale"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "unrelated.json"), []byte("keep"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := Run(context.Background(), cfg); err != nil {
		t.Fatal(err)
	}
	body, err := os.ReadFile(filepath.Join(dir, "u-1.json"))
	if err != nil || strings.Contains(string(body), "private@example.test") || !strings.Contains(string(body), `"total":1`) {
		t.Fatalf("invalid public statistics: %s %v", body, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "u-99.json")); !os.IsNotExist(err) {
		t.Fatal("stale output remains")
	}
	if data, _ := os.ReadFile(filepath.Join(dir, "unrelated.json")); string(data) != "keep" {
		t.Fatal("unrelated file changed")
	}
	changeDuringScan.Store(true)
	if err := Run(context.Background(), cfg); err == nil {
		t.Fatal("repository visibility change not reported")
	}
	if _, err := os.Stat(filepath.Join(dir, "u-1.json")); !os.IsNotExist(err) {
		t.Fatal("result remained after visibility changed during collection")
	}
	changeDuringScan.Store(false)
	private.Store(true)
	if err := Run(context.Background(), cfg); err != nil {
		t.Fatal(err)
	}
	body, err = os.ReadFile(filepath.Join(dir, "u-1.json"))
	if err != nil || strings.Contains(string(body), `"Go"`) || strings.Contains(string(body), `"total":1`) {
		t.Fatalf("private repository data remains: %s %v", body, err)
	}
}

func TestDiscoveryFailureRemovesOldIndex(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
	}))
	defer server.Close()
	var cfg config.Config
	cfg.Gitea.BaseURL = server.URL
	cfg.Gitea.CustomDir = t.TempDir()
	dir, err := frontend.ManagedDir(cfg.Gitea.CustomDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"index.json", "u-1.json"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(`{"old":true}`), 0644); err != nil {
			t.Fatal(err)
		}
	}
	if err := Run(context.Background(), cfg); err == nil {
		t.Fatal("discovery failure accepted")
	}
	for _, name := range []string{"index.json", "u-1.json"} {
		if _, err := os.Stat(filepath.Join(dir, name)); !os.IsNotExist(err) {
			t.Fatalf("stale %s remains", name)
		}
	}
}

func TestAttributionOrder(t *testing.T) {
	if !matches(" Example@Email.test ", []string{"example@email.test"}) || matches("", []string{""}) {
		t.Fatal("email or name matching failed")
	}
	var index struct {
		Users map[string]string `json:"users"`
	}
	if err := json.Unmarshal([]byte(`{"users":{"alice":"1"}}`), &index); err != nil || index.Users["alice"] != "1" {
		t.Fatal("invalid index")
	}
}
