package web

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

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
		{"/-/plus/admin", "127.0.0.1:1234", 404},
		{"/-/plus/invite", "127.0.0.1:1234", 404},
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
