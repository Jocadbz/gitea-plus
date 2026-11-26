package web

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"gitea-plus/internal/gitea"
	"gitea-plus/internal/store"
)

func TestRoutes(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	h := Handler(db, nil)
	for _, tc := range []struct {
		path, remote string
		want         int
	}{
		{"/-/plus/healthz", "192.0.2.1:1234", 200},
		{"/-/plus/readyz", "192.0.2.1:1234", 404},
		{"/-/plus/readyz", "127.0.0.1:1234", 200},
		{"/-/plus/assets/extension.js", "127.0.0.1:1234", 200},
		{"/-/plus/assets/unknown", "127.0.0.1:1234", 404},
		{"/-/plus/api/v1/me", "127.0.0.1:1234", 404},
	} {
		req := httptest.NewRequest(http.MethodGet, tc.path, nil)
		req.RemoteAddr = tc.remote
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != tc.want {
			t.Errorf("%s: got %d want %d", tc.path, rec.Code, tc.want)
		}
	}
}

func TestPublicProfile(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/private") {
			_, _ = w.Write([]byte(`{"id":2,"login":"private","visibility":"private","type":"User"}`))
			return
		}
		_, _ = w.Write([]byte(`{"id":1,"login":"alice","visibility":"public","type":"User","created":"2020-01-02T00:00:00Z","email":"secret@example.com"}`))
	}))
	defer upstream.Close()
	client, err := gitea.NewPublicClient(upstream.URL)
	if err != nil {
		t.Fatal(err)
	}
	h := Handler(nil, client)
	for _, tc := range []struct {
		path string
		code int
	}{
		{"/-/plus/api/v1/profiles/alice", 200},
		{"/-/plus/api/v1/profiles/private", 404},
	} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, tc.path, nil))
		if rec.Code != tc.code || rec.Header().Get("Cache-Control") != "no-store" || strings.Contains(rec.Body.String(), "secret@example.com") {
			t.Fatalf("%s: status %d body %q", tc.path, rec.Code, rec.Body.String())
		}
	}
}
