package web

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/png"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"gitea-plus/internal/gitea"
	"gitea-plus/internal/store"
)

func TestOAuthLoginAndLiveRevalidation(t *testing.T) {
	var admin atomic.Bool
	admin.Store(true)
	var public atomic.Bool
	public.Store(true)
	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/login/oauth/access_token":
			if r.Method != http.MethodPost || r.FormValue("code_verifier") == "" || r.FormValue("code") != "valid-code" {
				t.Error("invalid token request")
			}
			_, _ = w.Write([]byte(`{"access_token":"secret-token","token_type":"bearer"}`))
		case "/api/v1/user":
			if r.Header.Get("Authorization") != "Bearer secret-token" {
				t.Error("missing OAuth token")
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 42, "login": "alice", "is_admin": admin.Load(), "active": true, "prohibit_login": false})
		case "/api/v1/users/alice":
			if public.Load() {
				_, _ = w.Write([]byte(`{"id":42,"login":"alice","visibility":"public","type":"User"}`))
			} else {
				_, _ = w.Write([]byte(`{"id":42,"login":"alice","visibility":"private","type":"User"}`))
			}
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
	h.ServeHTTP(login, httptest.NewRequest("GET", "/-/plus/auth/login?return=/-/plus/settings", nil))
	location, err := url.Parse(login.Header().Get("Location"))
	if err != nil || login.Code != http.StatusFound || location.Query().Get("code_challenge_method") != "S256" || location.Query().Get("scope") != "read:user" {
		t.Fatalf("bad login redirect: %d %v", login.Code, err)
	}
	cookies := login.Result().Cookies()
	if len(cookies) != 1 || cookies[0].Name != preCookie {
		t.Fatal("missing OAuth binding cookie")
	}
	callback := httptest.NewRequest("GET", "/-/plus/auth/callback?state="+url.QueryEscape(location.Query().Get("state"))+"&code=valid-code", nil)
	callback.AddCookie(cookies[0])
	done := httptest.NewRecorder()
	h.ServeHTTP(done, callback)
	if done.Code != http.StatusSeeOther || done.Header().Get("Location") != "/-/plus/settings" {
		t.Fatalf("callback status %d", done.Code)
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
	adminReq := httptest.NewRequest("GET", "/-/plus/api/v1/admin/status", nil)
	adminReq.AddCookie(session)
	adminResponse := httptest.NewRecorder()
	h.ServeHTTP(adminResponse, adminReq)
	if adminResponse.Code != http.StatusOK {
		t.Fatalf("administrator denied: %d", adminResponse.Code)
	}
	admin.Store(false)
	adminResponse = httptest.NewRecorder()
	h.ServeHTTP(adminResponse, adminReq)
	if adminResponse.Code != http.StatusForbidden {
		t.Fatalf("demoted administrator accepted: %d", adminResponse.Code)
	}
	me := httptest.NewRequest("GET", "/-/plus/api/v1/me", nil)
	me.AddCookie(session)
	out := httptest.NewRecorder()
	h.ServeHTTP(out, me)
	if out.Code != http.StatusOK || !strings.Contains(out.Body.String(), `"is_admin":false`) || strings.Contains(out.Body.String(), "secret-token") {
		t.Fatalf("live role not enforced: %d %s", out.Code, out.Body.String())
	}
	var meBody struct {
		CSRF string `json:"csrf_token"`
	}
	if err := json.Unmarshal(out.Body.Bytes(), &meBody); err != nil || meBody.CSRF == "" {
		t.Fatal("missing CSRF token")
	}
	getSettings := httptest.NewRequest("GET", "/-/plus/api/v1/me/settings", nil)
	getSettings.AddCookie(session)
	settingsResponse := httptest.NewRecorder()
	h.ServeHTTP(settingsResponse, getSettings)
	if settingsResponse.Code != 200 {
		t.Fatalf("settings status %d", settingsResponse.Code)
	}
	body := `{"accent":"#123456","stats_visible":true,"badges_visible":false,"version":1}`
	patch := httptest.NewRequest("PATCH", "/-/plus/api/v1/me/settings", strings.NewReader(body))
	patch.AddCookie(session)
	patch.Header.Set("Content-Type", "application/json")
	patch.Header.Set("Origin", "https://git.example")
	patch.Header.Set("X-CSRF-Token", meBody.CSRF)
	settingsResponse = httptest.NewRecorder()
	h.ServeHTTP(settingsResponse, patch)
	if settingsResponse.Code != 200 || !strings.Contains(settingsResponse.Body.String(), `"version":2`) {
		t.Fatalf("settings update: %d %s", settingsResponse.Code, settingsResponse.Body.String())
	}
	var pngData bytes.Buffer
	if err := png.Encode(&pngData, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	var upload bytes.Buffer
	multipartWriter := multipart.NewWriter(&upload)
	part, err := multipartWriter.CreateFormFile("image", "banner.png")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = part.Write(pngData.Bytes())
	_ = multipartWriter.Close()
	uploadReq := httptest.NewRequest("POST", "/-/plus/api/v1/me/banner", &upload)
	uploadReq.Header.Set("Content-Type", multipartWriter.FormDataContentType())
	uploadReq.Header.Set("Origin", "https://git.example")
	uploadReq.Header.Set("X-CSRF-Token", meBody.CSRF)
	uploadReq.AddCookie(session)
	uploadResponse := httptest.NewRecorder()
	h.ServeHTTP(uploadResponse, uploadReq)
	if uploadResponse.Code != http.StatusSeeOther {
		t.Fatalf("banner upload: %d %s", uploadResponse.Code, uploadResponse.Body.String())
	}
	profileResponse := httptest.NewRecorder()
	h.ServeHTTP(profileResponse, httptest.NewRequest("GET", "/-/plus/api/v1/profiles/alice", nil))
	var profile struct {
		Banner struct {
			URL string `json:"url"`
		} `json:"banner"`
	}
	if err := json.Unmarshal(profileResponse.Body.Bytes(), &profile); err != nil || profile.Banner.URL == "" {
		t.Fatalf("banner missing: %s %v", profileResponse.Body.String(), err)
	}
	imageResponse := httptest.NewRecorder()
	h.ServeHTTP(imageResponse, httptest.NewRequest("GET", profile.Banner.URL, nil))
	if imageResponse.Code != 200 || imageResponse.Header().Get("Content-Type") != "image/png" || imageResponse.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("banner response: %d", imageResponse.Code)
	}
	if _, err := db.Exec(`INSERT INTO feature_flags(name,enabled) VALUES('banners',0)`); err != nil {
		t.Fatal(err)
	}
	imageResponse = httptest.NewRecorder()
	h.ServeHTTP(imageResponse, httptest.NewRequest("GET", profile.Banner.URL, nil))
	if imageResponse.Code != http.StatusNotFound {
		t.Fatalf("disabled banner remained available: %d", imageResponse.Code)
	}
	if _, err := db.Exec(`UPDATE feature_flags SET enabled=1 WHERE name='banners'`); err != nil {
		t.Fatal(err)
	}
	public.Store(false)
	imageResponse = httptest.NewRecorder()
	h.ServeHTTP(imageResponse, httptest.NewRequest("GET", profile.Banner.URL, nil))
	if imageResponse.Code != http.StatusNotFound {
		t.Fatalf("private banner remained available: %d", imageResponse.Code)
	}
	replay := httptest.NewRecorder()
	h.ServeHTTP(replay, callback)
	if replay.Code != http.StatusBadRequest {
		t.Fatal("replayed OAuth callback accepted")
	}
	logout := httptest.NewRequest("POST", "/-/plus/auth/logout", strings.NewReader(url.Values{"csrf": {meBody.CSRF}}.Encode()))
	logout.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	logout.Header.Set("Origin", "https://git.example")
	logout.AddCookie(session)
	loggedOut := httptest.NewRecorder()
	h.ServeHTTP(loggedOut, logout)
	if loggedOut.Code != http.StatusSeeOther {
		t.Fatalf("logout status %d", loggedOut.Code)
	}
	out = httptest.NewRecorder()
	h.ServeHTTP(out, me)
	if out.Code != http.StatusUnauthorized {
		t.Fatalf("logged-out session remained valid: %d", out.Code)
	}
}
