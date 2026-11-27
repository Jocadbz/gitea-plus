package web

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"embed"
	"encoding/hex"
	"net"
	"net/http"
	"strings"
	"time"

	"gitea-plus/internal/gitea"
)

//go:embed static/* templates/*
var assets embed.FS

const Version = "0.1.0-dev"

type Options struct {
	MaxRepositories int
	MaxPagesPerRepo int
	StatsTimeout    time.Duration
	EmailKey        []byte
	Background      context.Context
	repos           *repoCache
}

func Handler(db *sql.DB, upstream *gitea.Client) http.Handler {
	return handler(db, upstream, nil, Options{})
}

func HandlerWithOptions(db *sql.DB, upstream *gitea.Client, options Options) http.Handler {
	return handler(db, upstream, nil, options)
}

func HandlerWithOAuth(db *sql.DB, upstream *gitea.Client, cfg OAuthConfig, options Options) (http.Handler, error) {
	a, err := newAuthHandler(db, upstream, cfg)
	if err != nil {
		return nil, err
	}
	return handler(db, upstream, a, options), nil
}

func handler(db *sql.DB, upstream *gitea.Client, a *authHandler, options Options) http.Handler {
	if a != nil {
		options.EmailKey = a.config.Key
	}
	if len(options.EmailKey) != 32 {
		options.EmailKey = make([]byte, 32)
		if _, err := rand.Read(options.EmailKey); err != nil {
			options.EmailKey = nil
		}
	}
	options.repos = &repoCache{}
	if options.MaxRepositories <= 0 {
		options.MaxRepositories = 1000
	}
	if options.MaxPagesPerRepo <= 0 {
		options.MaxPagesPerRepo = 100
	}
	if options.StatsTimeout <= 0 {
		options.StatsTimeout = 120 * time.Second
	}
	mux := http.NewServeMux()
	if a != nil {
		mux.HandleFunc("GET /-/plus/auth/login", limitRequests(a.login))
		mux.HandleFunc("GET /-/plus/auth/callback", limitRequests(a.callback))
		mux.HandleFunc("POST /-/plus/auth/logout", a.logout)
		mux.HandleFunc("GET /-/plus/api/v1/me", a.me)
		mux.HandleFunc("GET /-/plus/settings", a.settingsPage)
		mux.HandleFunc("POST /-/plus/settings/author-email", a.authorEmail)
		mux.HandleFunc("POST /-/plus/settings/author-alias", a.authorAlias)
		mux.HandleFunc("POST /-/plus/settings/visibility", a.visibility)
	}
	if db != nil && upstream != nil {
		collect := publicStats(db, upstream, options)
		if options.Background != nil {
			background := newBackgroundScans(options.Background, collect)
			mux.HandleFunc("GET /-/plus/api/v1/profiles/{login}/stats", limitRequests(func(w http.ResponseWriter, r *http.Request) {
				if !background.visit(r.PathValue("login")) {
					w.Header().Set("Cache-Control", "no-store")
					w.Header().Set("Content-Type", "application/json; charset=utf-8")
					w.WriteHeader(http.StatusAccepted)
					_, _ = w.Write([]byte(`{"status":"pending"}`))
					return
				}
				collect(w, r)
			}))
		} else {
			mux.HandleFunc("GET /-/plus/api/v1/profiles/{login}/stats", limitRequests(collect))
		}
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
		if db == nil || db.PingContext(r.Context()) != nil {
			http.Error(w, "not ready", http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write([]byte("ok\n"))
	})
	mux.HandleFunc("GET /-/plus/assets/{name}", func(w http.ResponseWriter, r *http.Request) {
		name := r.PathValue("name")
		contentType := ""
		switch name {
		case "extension.css":
			contentType = "text/css; charset=utf-8"
		case "extension.js":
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
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		mux.ServeHTTP(w, r)
	})
}
