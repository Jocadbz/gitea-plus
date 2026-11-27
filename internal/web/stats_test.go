package web

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"gitea-plus/internal/auth"
	"gitea-plus/internal/gitea"
	"gitea-plus/internal/store"
)

func TestManyRepositoriesYieldPartialStats(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/v1/users/alice":
			_, _ = w.Write([]byte(`{"id":1,"login":"alice","visibility":"public","type":"User","email":"alice@example.test"}`))
		case r.URL.Path == "/api/v1/users/alice/repos" && r.URL.Query().Get("page") == "1":
			_, _ = w.Write([]byte("["))
			for i := 1; i <= 11; i++ {
				if i > 1 {
					_, _ = w.Write([]byte(","))
				}
				_, _ = fmt.Fprintf(w, `{"id":%d,"name":"repo%d","default_branch":"main","owner":{"id":1},"private":false,"internal":false,"fork":false,"mirror":false,"empty":true}`, i, i)
			}
			_, _ = w.Write([]byte("]"))
		case r.URL.Path == "/api/v1/users/alice/repos":
			_, _ = w.Write([]byte(`[]`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	db, err := store.Open(filepath.Join(t.TempDir(), "stats.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := store.Migrate(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	client, err := gitea.NewPublicClient(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	HandlerWithOptions(db, client, Options{MaxRepositories: 10}).ServeHTTP(rec, httptest.NewRequest("GET", "/-/plus/api/v1/profiles/alice/stats", nil))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"repositories_expected":11`) || !strings.Contains(rec.Body.String(), `"repositories_scanned":10`) || !strings.Contains(rec.Body.String(), `"status":"partial"`) {
		t.Fatalf("expected partial stats: %d %s", rec.Code, rec.Body.String())
	}
}

func TestPublicLanguagePrivacy(t *testing.T) {
	var repoLists atomic.Int32
	var change atomic.Bool
	var headChanged atomic.Bool
	var fullScans atomic.Int32
	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/users/alice":
			_, _ = w.Write([]byte(`{"id":1,"login":"alice","visibility":"public","type":"User","email":"alice@example.test"}`))
		case "/api/v1/users/alice/repos":
			if r.URL.Query().Get("page") != "1" {
				_, _ = w.Write([]byte(`[]`))
				return
			}
			n := repoLists.Add(1)
			if change.Load() && n%2 == 0 {
				_, _ = w.Write([]byte(`[]`))
				return
			}
			_, _ = w.Write([]byte(`[{"id":2,"name":"repo","default_branch":"main","owner":{"id":1},"private":false,"internal":false,"fork":false,"mirror":false,"empty":false}]`))
		case "/api/v1/repos/alice/repo/languages":
			_, _ = w.Write([]byte(`{"Go":300,"C":100}`))
		case "/api/v1/repos/alice/repo/commits":
			if r.URL.Query().Get("limit") == "50" {
				fullScans.Add(1)
			}
			if r.URL.Query().Get("page") != "1" {
				_, _ = w.Write([]byte(`[]`))
				return
			}
			date := time.Now().UTC().Format(time.RFC3339)
			head := "abc"
			if headChanged.Load() {
				head = "new-head"
			}
			first := `{"sha":"` + head + `","author":{"id":1},"commit":{"author":{"date":"` + date + `","email":"other@example.test"}},"parents":[],"stats":{"additions":5,"deletions":2}}`
			if r.URL.Query().Get("limit") == "1" {
				_, _ = w.Write([]byte("[" + first + "]"))
				return
			}
			second := `{"sha":"def","author":null,"commit":{"author":{"date":"` + date + `","email":"ALICE@example.test"}},"parents":[],"stats":{"additions":3,"deletions":1}}`
			third := `{"sha":"ghi","author":{"id":2},"commit":{"author":{"date":"` + date + `","email":"alice@example.test"}},"parents":[],"stats":{"additions":7,"deletions":4}}`
			fourth := `{"sha":"jkl","author":null,"commit":{"author":{"date":"` + date + `","email":"other@example.test","name":"Alice"}},"parents":[],"stats":{"additions":2,"deletions":0}}`
			fifth := `{"sha":"mno","author":null,"commit":{"author":{"date":"` + date + `","email":"other@example.test","name":"Alicia"}},"parents":[],"stats":{"additions":1,"deletions":0}}`
			sixth := `{"sha":"pqr","author":null,"commit":{"author":{"date":"` + date + `","email":"custom@example.test","name":"Someone"}},"parents":[],"stats":{"additions":4,"deletions":0}}`
			_, _ = w.Write([]byte("[" + first + "," + second + "," + third + "," + fourth + "," + fifth + "," + sixth + "]"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer mock.Close()
	db, err := store.Open(filepath.Join(t.TempDir(), "stats.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := store.Migrate(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO users(gitea_id,login,login_key) VALUES(1,'alice','alice'); INSERT INTO profiles(user_id,updated_at,author_alias) VALUES(1,0,'Alicia')`); err != nil {
		t.Fatal(err)
	}
	key := make([]byte, 32)
	if _, err := db.Exec(`INSERT INTO author_email_hashes(user_id,email_hash,source) VALUES(1,?,'custom')`, auth.EmailHash(key, "custom@example.test")); err != nil {
		t.Fatal(err)
	}
	client, err := gitea.NewPublicClient(mock.URL)
	if err != nil {
		t.Fatal(err)
	}
	h := HandlerWithOptions(db, client, Options{EmailKey: key})
	request := func() *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("GET", "/-/plus/api/v1/profiles/alice/stats", nil))
		return rec
	}
	rec := request()
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"total_bytes":400`) || !strings.Contains(rec.Body.String(), `"total":5`) || !strings.Contains(rec.Body.String(), `"additions":15`) || !strings.Contains(rec.Body.String(), `"email_matched_commits":2`) || !strings.Contains(rec.Body.String(), `"name_matched_commits":2`) || strings.Contains(rec.Body.String(), "example.test") {
		t.Fatalf("unexpected stats: %d %s", rec.Code, rec.Body.String())
	}
	firstScans := fullScans.Load()
	rec = request()
	if rec.Code != 200 || fullScans.Load() != firstScans {
		t.Fatalf("unchanged history was not reused: %d scans before=%d after=%d", rec.Code, firstScans, fullScans.Load())
	}
	headChanged.Store(true)
	rec = request()
	if rec.Code != 200 || fullScans.Load() <= firstScans {
		t.Fatal("changed HEAD did not trigger a new history scan")
	}
	change.Store(true)
	rec = request()
	if rec.Code != http.StatusServiceUnavailable || strings.Contains(rec.Body.String(), "400") {
		t.Fatalf("visibility change leaked stats: %d %s", rec.Code, rec.Body.String())
	}
}
