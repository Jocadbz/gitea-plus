package web

import (
	"crypto/sha256"
	"database/sql"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"strings"
	"time"

	"gitea-plus/internal/gitea"
)

//go:embed static/* templates/*
var assets embed.FS

func Handler(db *sql.DB, upstream *gitea.Client) http.Handler {
	return handler(db, upstream, nil)
}

// HandlerWithOAuth enables the authentication routes using explicitly
// configured credentials. Callers should validate configuration before use.
func HandlerWithOAuth(db *sql.DB, upstream *gitea.Client, cfg OAuthConfig) (http.Handler, error) {
	a, err := newAuthHandler(db, upstream, cfg)
	if err != nil {
		return nil, err
	}
	return handler(db, upstream, a), nil
}

func handler(db *sql.DB, upstream *gitea.Client, a *authHandler) http.Handler {
	mux := http.NewServeMux()
	if a != nil {
		mux.HandleFunc("GET /-/plus/auth/login", a.login)
		mux.HandleFunc("GET /-/plus/auth/callback", a.callback)
		mux.HandleFunc("POST /-/plus/auth/logout", a.logout)
		mux.HandleFunc("GET /-/plus/api/v1/me", a.me)
		mux.HandleFunc("GET /-/plus/api/v1/me/settings", a.settings)
		mux.HandleFunc("PATCH /-/plus/api/v1/me/settings", a.settings)
		mux.HandleFunc("GET /-/plus/settings", a.settingsPage)
		mux.HandleFunc("POST /-/plus/settings", a.settingsForm)
	}
	mux.HandleFunc("GET /-/plus/healthz", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write([]byte("ok\n"))
	})
	mux.HandleFunc("GET /-/plus/readyz", func(w http.ResponseWriter, r *http.Request) {
		host, _, err := net.SplitHostPort(r.RemoteAddr)
		if err != nil || net.ParseIP(host) == nil || !net.ParseIP(host).IsLoopback() {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		if err := db.PingContext(r.Context()); err != nil {
			http.Error(w, "not ready", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write([]byte("ok\n"))
	})
	mux.HandleFunc("GET /-/plus/assets/{name}", func(w http.ResponseWriter, r *http.Request) {
		name := r.PathValue("name")
		var contentType string
		switch name {
		case "extension.css":
			contentType = "text/css; charset=utf-8"
		case "extension.js", "settings.js":
			contentType = "text/javascript; charset=utf-8"
		default:
			http.NotFound(w, r)
			return
		}
		b, err := assets.ReadFile("static/" + name)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		hash := sha256.Sum256(b)
		etag := `"` + hex.EncodeToString(hash[:]) + `"`
		w.Header().Set("ETag", etag)
		w.Header().Set("Cache-Control", "public, max-age=0, must-revalidate")
		w.Header().Set("Content-Type", contentType)
		if strings.TrimSpace(r.Header.Get("If-None-Match")) == etag {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		_, _ = w.Write(b)
	})
	mux.HandleFunc("GET /-/plus/api/v1/profiles/{login}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if upstream == nil {
			http.Error(w, "unavailable", http.StatusServiceUnavailable)
			return
		}
		user, err := upstream.User(r.Context(), r.PathValue("login"))
		if errors.Is(err, gitea.ErrNotPublic) {
			http.NotFound(w, r)
			return
		}
		if err != nil {
			http.Error(w, "unavailable", http.StatusServiceUnavailable)
			return
		}
		type publicIdentity struct {
			ID        int64      `json:"id"`
			Login     string     `json:"login"`
			CreatedAt *time.Time `json:"created_at"`
		}
		identity := publicIdentity{ID: user.ID, Login: user.Login}
		now := time.Now().UTC()
		if !user.Created.IsZero() && !user.Created.After(now) {
			created := user.Created.UTC()
			identity.CreatedAt = &created
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(struct {
			SchemaVersion int            `json:"schema_version"`
			User          publicIdentity `json:"user"`
		}{SchemaVersion: 1, User: identity})
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		mux.ServeHTTP(w, r)
	})
}
