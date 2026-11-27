package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"gitea-plus/internal/gitea"
	"gitea-plus/internal/invites"
	"gitea-plus/internal/store"
)

func TestInviteCreatesAtMostOneAccount(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/admin/users" || r.Method != http.MethodPost || r.Header.Get("Authorization") != "token provision-secret" {
			t.Error("invalid provisioning request")
		}
		calls.Add(1)
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"id":55,"login":"newuser","is_admin":false}`))
	}))
	defer server.Close()
	db, err := store.Open(filepath.Join(t.TempDir(), "invites.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := store.Migrate(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO users(gitea_id,login,login_key) VALUES (1,'admin','admin')`); err != nil {
		t.Fatal(err)
	}
	_, token, err := (invites.Store{DB: db}).Create(context.Background(), 1, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	client, err := gitea.NewPublicClient(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	h, err := HandlerWithOAuth(db, client, OAuthConfig{PublicOrigin: "https://git.example", Upstream: server.URL, ClientID: "test", ClientSecret: "test", Key: make([]byte, 32), ProvisioningToken: "provision-secret"}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	page := httptest.NewRecorder()
	h.ServeHTTP(page, httptest.NewRequest("GET", "/-/plus/invite", nil))
	if page.Code != 200 || len(page.Result().Cookies()) != 1 {
		t.Fatalf("invite page: %d", page.Code)
	}
	cookie := page.Result().Cookies()[0]
	values := url.Values{
		"csrf": {cookie.Value}, "token": {token}, "username": {"newuser"},
		"email": {"new@example.com"}, "password": {"long-password-123"}, "password_confirmation": {"long-password-123"},
	}
	for attempt := 0; attempt < 2; attempt++ {
		req := httptest.NewRequest("POST", "/-/plus/invite", strings.NewReader(values.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Origin", "https://git.example")
		req.AddCookie(cookie)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if attempt == 0 && rec.Code != 200 {
			t.Fatalf("registration: %d %s", rec.Code, rec.Body.String())
		}
		if attempt == 1 && rec.Code == 200 {
			t.Fatal("invite replay accepted")
		}
	}
	if calls.Load() != 1 {
		t.Fatalf("provisioning calls: %d", calls.Load())
	}
}

func TestInviteAmbiguousFailureIsNotRetried(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		http.Error(w, "failure", http.StatusConflict)
	}))
	defer server.Close()
	db, err := store.Open(filepath.Join(t.TempDir(), "invites.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := store.Migrate(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO users(gitea_id,login,login_key) VALUES (1,'admin','admin')`); err != nil {
		t.Fatal(err)
	}
	id, token, err := (invites.Store{DB: db}).Create(context.Background(), 1, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	client, err := gitea.NewPublicClient(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	h, err := HandlerWithOAuth(db, client, OAuthConfig{PublicOrigin: "https://git.example", Upstream: server.URL, ClientID: "test", ClientSecret: "test", Key: make([]byte, 32), ProvisioningToken: "secret"}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	page := httptest.NewRecorder()
	h.ServeHTTP(page, httptest.NewRequest("GET", "/-/plus/invite", nil))
	cookie := page.Result().Cookies()[0]
	values := url.Values{"csrf": {cookie.Value}, "token": {token}, "username": {"newuser"}, "email": {"new@example.com"}, "password": {"long-password-123"}, "password_confirmation": {"long-password-123"}}
	for i := 0; i < 2; i++ {
		req := httptest.NewRequest("POST", "/-/plus/invite", strings.NewReader(values.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Origin", "https://git.example")
		req.AddCookie(cookie)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code == 200 {
			t.Fatal("ambiguous registration succeeded")
		}
	}
	var state string
	if err := db.QueryRow(`SELECT state FROM invites WHERE id=?`, id).Scan(&state); err != nil || state != "uncertain" || calls.Load() != 1 {
		t.Fatalf("state=%s calls=%d err=%v", state, calls.Load(), err)
	}
}
