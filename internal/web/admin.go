package web

import (
	"encoding/json"
	"html/template"
	"net/http"

	"gitea-plus/internal/auth"
)

func (a *authHandler) admin(r *http.Request) (auth.Session, int64, bool) {
	session, identity, err := a.authenticate(r)
	if err != nil || !identity.IsAdmin {
		return auth.Session{}, 0, false
	}
	return session, identity.ID, true
}

func (a *authHandler) adminPage(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Content-Security-Policy", "default-src 'self'; object-src 'none'; base-uri 'none'; frame-ancestors 'none'; form-action 'self'")
	session, _, ok := a.admin(r)
	if !ok {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	tmpl, err := template.ParseFS(assets, "templates/admin.html")
	if err != nil {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = tmpl.Execute(w, struct {
		CSRF      string
		InviteURL string
	}{CSRF: session.CSRFToken})
}

func (a *authHandler) adminStatus(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	if _, _, ok := a.admin(r); !ok {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	if err := a.db.PingContext(r.Context()); err != nil {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return
	}
	var count int
	if err := a.db.QueryRowContext(r.Context(), `SELECT count(*) FROM schema_migrations`).Scan(&count); err != nil {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(map[string]any{"database": "ok", "migrations": count, "automatic_provisioning": false})
}
