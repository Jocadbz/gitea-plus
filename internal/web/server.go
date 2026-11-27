package web

import (
	"crypto/sha256"
	"database/sql"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"html/template"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"gitea-plus/internal/gitea"
)

//go:embed static/* templates/*
var assets embed.FS

const Version = "0.1.0-dev"

func Handler(db *sql.DB, upstream *gitea.Client) http.Handler {
	return handler(db, upstream, nil, Options{})
}

// HandlerWithOAuth enables the authentication routes using explicitly
// configured credentials. Callers should validate configuration before use.
func HandlerWithOAuth(db *sql.DB, upstream *gitea.Client, cfg OAuthConfig, options Options) (http.Handler, error) {
	a, err := newAuthHandler(db, upstream, cfg)
	if err != nil {
		return nil, err
	}
	return handler(db, upstream, a, options), nil
}

type Landing struct {
	Title, Intro, Website string
	InvitesEnabled        bool
}

type Options struct {
	Landing
	MaxRepositories int
	MaxPagesPerRepo int
	StatsTimeout    time.Duration
}

func HandlerWithOptions(db *sql.DB, upstream *gitea.Client, options Options) http.Handler {
	return handler(db, upstream, nil, options)
}

func handler(db *sql.DB, upstream *gitea.Client, a *authHandler, options Options) http.Handler {
	landing := options.Landing
	if options.MaxRepositories <= 0 {
		options.MaxRepositories = 10
	}
	if options.MaxPagesPerRepo <= 0 {
		options.MaxPagesPerRepo = 3
	}
	if options.StatsTimeout <= 0 {
		options.StatsTimeout = 25 * time.Second
	}
	if landing.Title == "" {
		landing.Title = "jocadbz // git"
	}
	if landing.Intro == "" {
		landing.Intro = "Personal Git hosting, projects and experiments."
	}
	if landing.Website == "" {
		landing.Website = "https://jocadbz.xyz"
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /-/plus/{$}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; object-src 'none'; base-uri 'none'; frame-ancestors 'none'; form-action 'self'")
		tmpl, err := template.ParseFS(assets, "templates/landing.html")
		if err != nil {
			http.Error(w, "unavailable", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		current := landing
		if current.InvitesEnabled && db != nil {
			enabled, err := featureEnabled(r.Context(), db, "invitations")
			if err != nil || !enabled {
				current.InvitesEnabled = false
			}
		}
		_ = tmpl.Execute(w, current)
	})
	mux.HandleFunc("GET /-/plus/api/v1/landing", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(struct {
			Title   string `json:"title"`
			Intro   string `json:"intro"`
			Website string `json:"website"`
		}{landing.Title, landing.Intro, landing.Website})
	})
	if a != nil {
		mux.HandleFunc("GET /-/plus/auth/login", limitRequests(a.login))
		mux.HandleFunc("GET /-/plus/auth/callback", limitRequests(a.callback))
		mux.HandleFunc("POST /-/plus/auth/logout", a.logout)
		mux.HandleFunc("GET /-/plus/api/v1/me", a.me)
		mux.HandleFunc("GET /-/plus/api/v1/me/settings", a.settings)
		mux.HandleFunc("PATCH /-/plus/api/v1/me/settings", a.settings)
		mux.HandleFunc("GET /-/plus/settings", a.settingsPage)
		mux.HandleFunc("POST /-/plus/settings", a.settingsForm)
		mux.HandleFunc("POST /-/plus/api/v1/me/banner", a.banner)
		mux.HandleFunc("DELETE /-/plus/api/v1/me/banner", a.banner)
		mux.HandleFunc("POST /-/plus/banner/remove", a.banner)
		mux.HandleFunc("GET /-/plus/admin", a.adminPage)
		mux.HandleFunc("GET /-/plus/api/v1/admin/status", a.adminStatus)
		mux.HandleFunc("POST /-/plus/admin/invites", limitRequests(a.createInvite))
		mux.HandleFunc("POST /-/plus/admin/invites/{id}", limitRequests(a.manageInvite))
		mux.HandleFunc("POST /-/plus/admin/features", limitRequests(a.setFeature))
		mux.HandleFunc("GET /-/plus/invite", limitRequests(a.invitePage))
		mux.HandleFunc("POST /-/plus/invite", limitRequests(a.redeemInvite))
	}
	if db != nil && upstream != nil {
		mux.HandleFunc("GET /-/plus/api/v1/profiles/{login}/banner/{revision}", publicBanner(db, upstream))
		mux.HandleFunc("GET /-/plus/api/v1/profiles/{login}/stats", limitRequests(publicStats(db, upstream, options)))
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
		case "extension.js", "settings.js", "invite.js":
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
		var banner *struct {
			URL string `json:"url"`
			Alt string `json:"alt"`
		}
		var accent *string
		if db != nil {
			bannerEnabled, err := featureEnabled(r.Context(), db, "banners")
			if err != nil {
				http.Error(w, "unavailable", http.StatusServiceUnavailable)
				return
			}
			var revision, alt string
			if bannerEnabled {
				err = db.QueryRowContext(r.Context(), `SELECT revision,alt FROM banners WHERE user_id=?`, user.ID).Scan(&revision, &alt)
				if err == nil {
					banner = &struct {
						URL string `json:"url"`
						Alt string `json:"alt"`
					}{URL: "/-/plus/api/v1/profiles/" + url.PathEscape(user.Login) + "/banner/" + url.PathEscape(revision), Alt: alt}
				} else if !errors.Is(err, sql.ErrNoRows) {
					http.Error(w, "unavailable", http.StatusServiceUnavailable)
					return
				}
			}
			var value sql.NullString
			err = db.QueryRowContext(r.Context(), `SELECT accent FROM profiles WHERE user_id=?`, user.ID).Scan(&value)
			if err == nil && value.Valid {
				accent = &value.String
			} else if err != nil && !errors.Is(err, sql.ErrNoRows) {
				http.Error(w, "unavailable", http.StatusServiceUnavailable)
				return
			}
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(struct {
			SchemaVersion int            `json:"schema_version"`
			User          publicIdentity `json:"user"`
			Banner        any            `json:"banner"`
			Accent        *string        `json:"accent"`
		}{SchemaVersion: 1, User: identity, Banner: banner, Accent: accent})
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		mux.ServeHTTP(w, r)
	})
}
