package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"gitea-plus/internal/gitea"
	"gitea-plus/internal/store"
)

func TestPublicLanguagePrivacy(t *testing.T) {
	var repoLists atomic.Int32
	var change atomic.Bool
	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/users/alice":
			_, _ = w.Write([]byte(`{"id":1,"login":"alice","visibility":"public","type":"User"}`))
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
			if r.URL.Query().Get("page") != "1" {
				_, _ = w.Write([]byte(`[]`))
				return
			}
			_, _ = w.Write([]byte(`[{"sha":"abc","author":{"id":1},"commit":{"author":{"date":"` + time.Now().UTC().Format(time.RFC3339) + `"}},"parents":[],"stats":{"additions":5,"deletions":2}}]`))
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
	client, err := gitea.NewPublicClient(mock.URL)
	if err != nil {
		t.Fatal(err)
	}
	h := Handler(db, client)
	request := func() *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("GET", "/-/plus/api/v1/profiles/alice/stats", nil))
		return rec
	}
	rec := request()
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"total_bytes":400`) || !strings.Contains(rec.Body.String(), `"total":1`) || !strings.Contains(rec.Body.String(), `"additions":5`) {
		t.Fatalf("unexpected stats: %d %s", rec.Code, rec.Body.String())
	}
	change.Store(true)
	rec = request()
	if rec.Code != http.StatusServiceUnavailable || strings.Contains(rec.Body.String(), "400") {
		t.Fatalf("visibility change leaked stats: %d %s", rec.Code, rec.Body.String())
	}
	change.Store(false)
	if _, err := db.Exec(`INSERT INTO feature_flags(name,enabled) VALUES('statistics',0)`); err != nil {
		t.Fatal(err)
	}
	rec = request()
	if rec.Code != http.StatusNotFound {
		t.Fatalf("disabled statistics returned %d", rec.Code)
	}
}
