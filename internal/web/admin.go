package web

import (
	"encoding/json"
	"errors"
	"html/template"
	"net/http"
	"strconv"
	"time"

	"gitea-plus/internal/auth"
	"gitea-plus/internal/invites"
)

type inviteRow struct {
	ID, State, Login string
	Expires          int64
}

type adminData struct {
	CSRF, InviteURL string
	InviteEnabled   bool
	Invites         []inviteRow
	Features        []featureRow
	Audit           []auditRow
}

type auditRow struct {
	Actor, Action, Target, Result string
	Created                       int64
}

type featureRow struct {
	Name    string
	Enabled bool
}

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
	data := adminData{CSRF: session.CSRFToken, InviteEnabled: a.config.ProvisioningToken != ""}
	for _, name := range []string{"banners", "statistics", "badges", "invitations"} {
		enabled, err := featureEnabled(r.Context(), a.db, name)
		if err != nil {
			http.Error(w, "unavailable", http.StatusServiceUnavailable)
			return
		}
		data.Features = append(data.Features, featureRow{Name: name, Enabled: enabled})
		if name == "invitations" {
			data.InviteEnabled = data.InviteEnabled && enabled
		}
	}
	rows, err := a.db.QueryContext(r.Context(), `SELECT id,state,COALESCE(requested_login,''),expires_at FROM invites ORDER BY created_at DESC LIMIT 100`)
	if err != nil {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return
	}
	defer rows.Close()
	for rows.Next() {
		var item inviteRow
		if err := rows.Scan(&item.ID, &item.State, &item.Login, &item.Expires); err != nil {
			http.Error(w, "unavailable", http.StatusServiceUnavailable)
			return
		}
		data.Invites = append(data.Invites, item)
	}
	if err := rows.Err(); err != nil {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return
	}
	rows.Close()
	audit, err := a.db.QueryContext(r.Context(), `SELECT COALESCE(CAST(actor_user_id AS TEXT),'system'), action, target_type || ':' || target_id, result, created_at FROM audit_events ORDER BY id DESC LIMIT 50`)
	if err != nil {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return
	}
	defer audit.Close()
	for audit.Next() {
		var row auditRow
		if err := audit.Scan(&row.Actor, &row.Action, &row.Target, &row.Result, &row.Created); err != nil {
			http.Error(w, "unavailable", http.StatusServiceUnavailable)
			return
		}
		data.Audit = append(data.Audit, row)
	}
	if err := audit.Err(); err != nil {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return
	}
	tmpl, err := template.ParseFS(assets, "templates/admin.html")
	if err != nil {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = tmpl.Execute(w, data)
}

func (a *authHandler) setFeature(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	session, actor, ok := a.admin(r)
	if !ok {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if err := r.ParseForm(); err != nil || !auth.CheckCSRF(r, a.config.PublicOrigin, session.CSRFToken, r.PostForm.Get("csrf")) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	name := r.PostForm.Get("name")
	switch name {
	case "banners", "statistics", "badges", "invitations":
	default:
		http.Error(w, "invalid feature", http.StatusBadRequest)
		return
	}
	value := r.PostForm.Get("enabled")
	if value != "0" && value != "1" {
		http.Error(w, "invalid feature", http.StatusBadRequest)
		return
	}
	tx, err := a.db.BeginTx(r.Context(), nil)
	if err != nil {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(r.Context(), `INSERT INTO feature_flags(name,enabled) VALUES(?,?) ON CONFLICT(name) DO UPDATE SET enabled=excluded.enabled`, name, value); err != nil {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return
	}
	if _, err := tx.ExecContext(r.Context(), `INSERT INTO audit_events(actor_user_id,action,target_type,target_id,result,created_at,safe_detail) VALUES(?,'feature.set','feature',?,'success',?,?)`, actor, name, time.Now().UTC().Unix(), value); err != nil {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return
	}
	if err := tx.Commit(); err != nil {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return
	}
	http.Redirect(w, r, "/-/plus/admin", http.StatusSeeOther)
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
	invitesEnabled, err := featureEnabled(r.Context(), a.db, "invitations")
	if err != nil {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(map[string]any{"version": Version, "database": "ok", "migrations": count, "automatic_provisioning": a.config.ProvisioningToken != "" && invitesEnabled})
}

func (a *authHandler) manageInvite(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	session, actor, ok := a.admin(r)
	if !ok {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if err := r.ParseForm(); err != nil || !auth.CheckCSRF(r, a.config.PublicOrigin, session.CSRFToken, r.PostForm.Get("csrf")) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	book := invites.Store{DB: a.db}
	var err error
	if r.PostForm.Get("action") == "revoke" {
		err = book.Revoke(r.Context(), r.PathValue("id"), actor)
	} else if r.PostForm.Get("action") == "resolve" {
		userID := int64(0)
		if value := r.PostForm.Get("user_id"); value != "" {
			userID, err = strconv.ParseInt(value, 10, 64)
			if err != nil || userID <= 0 {
				http.Error(w, "invalid user ID", http.StatusUnprocessableEntity)
				return
			}
		}
		err = book.Resolve(r.Context(), r.PathValue("id"), actor, userID, r.PostForm.Get("reason"))
	} else {
		http.Error(w, "invalid action", http.StatusBadRequest)
		return
	}
	if errors.Is(err, invites.ErrUnavailable) {
		http.Error(w, "invitation unavailable", http.StatusConflict)
		return
	}
	if err != nil {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return
	}
	http.Redirect(w, r, "/-/plus/admin", http.StatusSeeOther)
}
