package web

import (
	"database/sql"
	"html/template"
	"net/http"
	"net/mail"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"gitea-plus/internal/auth"
)

func (a *authHandler) settingsPage(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Content-Security-Policy", "default-src 'self'; object-src 'none'; base-uri 'none'; frame-ancestors 'none'; form-action 'self'")
	session, identity, err := a.authenticate(r)
	if err != nil {
		http.Redirect(w, r, "/-/plus/auth/login?return=/-/plus/settings", http.StatusSeeOther)
		return
	}
	if _, err := a.db.ExecContext(r.Context(), `INSERT INTO profiles(user_id,updated_at) VALUES(?,?) ON CONFLICT(user_id) DO NOTHING`, identity.ID, time.Now().UTC().Unix()); err != nil {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return
	}
	tmpl, err := template.ParseFS(assets, "templates/settings.html")
	if err != nil {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return
	}
	var customEmail, statsVisible bool
	var alias sql.NullString
	if err := a.db.QueryRowContext(r.Context(), `SELECT EXISTS(SELECT 1 FROM author_email_hashes WHERE user_id=? AND source='custom'), author_alias, stats_visible FROM profiles WHERE user_id=?`, identity.ID, identity.ID).Scan(&customEmail, &alias, &statsVisible); err != nil {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = tmpl.Execute(w, struct {
		Login          string
		CSRF           string
		HasCustomEmail bool
		AuthorAlias    string
		StatsVisible   bool
	}{identity.Login, session.CSRFToken, customEmail, alias.String, statsVisible})
}

func (a *authHandler) visibility(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	session, identity, err := a.authenticate(r)
	if err != nil {
		http.Error(w, "authentication required", http.StatusUnauthorized)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if err := r.ParseForm(); err != nil || !auth.CheckCSRF(r, a.config.PublicOrigin, session.CSRFToken, r.PostForm.Get("csrf")) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	visible := r.PostForm.Get("visible") == "on"
	if _, err := a.db.ExecContext(r.Context(), `INSERT INTO profiles(user_id,updated_at,stats_visible) VALUES(?,?,?) ON CONFLICT(user_id) DO UPDATE SET stats_visible=excluded.stats_visible,updated_at=excluded.updated_at`, identity.ID, time.Now().UTC().Unix(), visible); err != nil {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return
	}
	http.Redirect(w, r, "/-/plus/settings", http.StatusSeeOther)
}

func (a *authHandler) authorAlias(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	session, identity, err := a.authenticate(r)
	if err != nil {
		http.Error(w, "authentication required", http.StatusUnauthorized)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if err := r.ParseForm(); err != nil || !auth.CheckCSRF(r, a.config.PublicOrigin, session.CSRFToken, r.PostForm.Get("csrf")) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	alias := strings.TrimSpace(r.PostForm.Get("alias"))
	if !utf8.ValidString(alias) || utf8.RuneCountInString(alias) > 128 || strings.IndexFunc(alias, unicode.IsControl) >= 0 {
		http.Error(w, "invalid alias", http.StatusUnprocessableEntity)
		return
	}
	var value any
	if alias != "" {
		value = alias
	}
	if _, err := a.db.ExecContext(r.Context(), `INSERT INTO profiles(user_id,updated_at,author_alias) VALUES(?,?,?) ON CONFLICT(user_id) DO UPDATE SET author_alias=excluded.author_alias,updated_at=excluded.updated_at`, identity.ID, time.Now().UTC().Unix(), value); err != nil {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return
	}
	http.Redirect(w, r, "/-/plus/settings", http.StatusSeeOther)
}

func (a *authHandler) authorEmail(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	session, identity, err := a.authenticate(r)
	if err != nil {
		http.Error(w, "authentication required", http.StatusUnauthorized)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if err := r.ParseForm(); err != nil || !auth.CheckCSRF(r, a.config.PublicOrigin, session.CSRFToken, r.PostForm.Get("csrf")) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	email := strings.TrimSpace(r.PostForm.Get("email"))
	if email != "" {
		address, err := mail.ParseAddress(email)
		if err != nil || address.Address != email || len(email) > 254 {
			http.Error(w, "invalid email", http.StatusUnprocessableEntity)
			return
		}
	}
	tx, err := a.db.BeginTx(r.Context(), nil)
	if err != nil {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(r.Context(), `DELETE FROM author_email_hashes WHERE user_id=? AND source='custom'`, identity.ID); err != nil {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return
	}
	if email != "" {
		if _, err := tx.ExecContext(r.Context(), `INSERT INTO author_email_hashes(user_id,email_hash,source) VALUES(?,?,'custom')`, identity.ID, auth.EmailHash(a.config.Key, email)); err != nil {
			http.Error(w, "unavailable", http.StatusServiceUnavailable)
			return
		}
	}
	if err := tx.Commit(); err != nil {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return
	}
	http.Redirect(w, r, "/-/plus/settings", http.StatusSeeOther)
}
