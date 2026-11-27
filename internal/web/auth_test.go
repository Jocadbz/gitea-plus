package web

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"gitea-plus/internal/gitea"
	"gitea-plus/internal/store"
)

func TestOAuthAndAttributionSettings(t *testing.T) {
	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/login/oauth/access_token":
			if r.FormValue("code_verifier") == "" {
				t.Error("missing PKCE verifier")
			}
			_, _ = w.Write([]byte(`{"access_token":"secret-token","token_type":"bearer"}`))
		case "/api/v1/user":
			_, _ = w.Write([]byte(`{"id":42,"login":"alice","is_admin":false,"active":true,"prohibit_login":false}`))
		case "/api/v1/user/emails":
			_, _ = w.Write([]byte(`[{"email":"private@example.test","verified":true}]`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer mock.Close()
	db, err := store.Open(filepath.Join(t.TempDir(), "auth.db"))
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
	h, err := HandlerWithOAuth(db, client, OAuthConfig{PublicOrigin: "https://git.example", Upstream: mock.URL, ClientID: "client", ClientSecret: "secret", Key: make([]byte, 32)}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	login := httptest.NewRecorder()
	h.ServeHTTP(login, httptest.NewRequest("GET", "/-/plus/auth/login", nil))
	location, err := url.Parse(login.Header().Get("Location"))
	if err != nil || login.Code != http.StatusFound || location.Query().Get("scope") != "read:user" {
		t.Fatal("invalid login")
	}
	callback := httptest.NewRequest("GET", "/-/plus/auth/callback?state="+url.QueryEscape(location.Query().Get("state"))+"&code=valid", nil)
	callback.AddCookie(login.Result().Cookies()[0])
	done := httptest.NewRecorder()
	h.ServeHTTP(done, callback)
	if done.Code != http.StatusSeeOther {
		t.Fatalf("callback: %d", done.Code)
	}
	var session *http.Cookie
	for _, c := range done.Result().Cookies() {
		if c.Name == "gp_session" {
			session = c
		}
	}
	if session == nil || !session.Secure || !session.HttpOnly {
		t.Fatal("missing secure session")
	}
	var hash []byte
	if err := db.QueryRow(`SELECT email_hash FROM author_email_hashes WHERE user_id=42 AND source='verified'`).Scan(&hash); err != nil || len(hash) != 32 {
		t.Fatalf("verified email not hashed: %v", err)
	}
	me := httptest.NewRequest("GET", "/-/plus/api/v1/me", nil)
	me.AddCookie(session)
	out := httptest.NewRecorder()
	h.ServeHTTP(out, me)
	var result struct {
		CSRF string `json:"csrf_token"`
	}
	if err := json.Unmarshal(out.Body.Bytes(), &result); err != nil || result.CSRF == "" {
		t.Fatal("missing CSRF token")
	}
	form := httptest.NewRequest("POST", "/-/plus/settings/author-email", strings.NewReader(url.Values{"csrf": {result.CSRF}, "email": {"git@example.test"}}.Encode()))
	form.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	form.Header.Set("Origin", "https://git.example")
	form.AddCookie(session)
	saved := httptest.NewRecorder()
	h.ServeHTTP(saved, form)
	if saved.Code != http.StatusSeeOther {
		t.Fatalf("email save: %d", saved.Code)
	}
	if err := db.QueryRow(`SELECT email_hash FROM author_email_hashes WHERE user_id=42 AND source='custom'`).Scan(&hash); err != nil || len(hash) != 32 || strings.Contains(string(hash), "git@example.test") {
		t.Fatalf("custom email not hashed: %v", err)
	}
	replay := httptest.NewRecorder()
	h.ServeHTTP(replay, callback)
	if replay.Code != http.StatusBadRequest {
		t.Fatal("OAuth state replay accepted")
	}
}
