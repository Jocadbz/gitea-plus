package web

import (
	"bytes"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"html/template"
	"io"
	"net/http"
	"net/mail"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"gitea-plus/internal/auth"
	"gitea-plus/internal/invites"
)

var inviteUsername = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,38}$`)

const inviteCookie = "gp_invite_csrf"

func (a *authHandler) invitePage(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Content-Security-Policy", "default-src 'self'; object-src 'none'; base-uri 'none'; frame-ancestors 'none'; form-action 'self'")
	enabled, err := featureEnabled(r.Context(), a.db, "invitations")
	if a.config.ProvisioningToken == "" || err != nil || !enabled {
		http.Error(w, "registration unavailable", http.StatusServiceUnavailable)
		return
	}
	token := make([]byte, 32)
	if _, err := rand.Read(token); err != nil {
		http.Error(w, "registration unavailable", http.StatusServiceUnavailable)
		return
	}
	csrf := base64.RawURLEncoding.EncodeToString(token)
	http.SetCookie(w, &http.Cookie{Name: inviteCookie, Value: csrf, Path: "/-/plus/invite", Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode, MaxAge: 600})
	tmpl, err := template.ParseFS(assets, "templates/invite.html")
	if err != nil {
		http.Error(w, "registration unavailable", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = tmpl.Execute(w, struct{ CSRF string }{csrf})
}

func (a *authHandler) redeemInvite(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; base-uri 'none'; frame-ancestors 'none'; form-action 'none'")
	enabled, err := featureEnabled(r.Context(), a.db, "invitations")
	if a.config.ProvisioningToken == "" || err != nil || !enabled {
		http.Error(w, "registration unavailable", http.StatusServiceUnavailable)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "invalid registration", http.StatusBadRequest)
		return
	}
	cookie, err := r.Cookie(inviteCookie)
	if err != nil || !auth.CheckCSRF(r, a.config.PublicOrigin, cookie.Value, r.PostForm.Get("csrf")) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	username := strings.TrimSpace(r.PostForm.Get("username"))
	email := strings.TrimSpace(r.PostForm.Get("email"))
	password := r.PostForm.Get("password")
	confirmation := r.PostForm.Get("password_confirmation")
	address, err := mail.ParseAddress(email)
	if !inviteUsername.MatchString(username) || strings.Contains(username, "..") || err != nil || address.Address != email ||
		len(email) > 254 || !utf8.ValidString(password) || utf8.RuneCountInString(password) < 12 || len(password) > 1024 ||
		subtle.ConstantTimeCompare([]byte(password), []byte(confirmation)) != 1 {
		http.Error(w, "invalid registration", http.StatusUnprocessableEntity)
		return
	}
	book := invites.Store{DB: a.db}
	id, attempt, err := book.Reserve(r.Context(), r.PostForm.Get("token"), username)
	if err != nil {
		http.Error(w, "invitation unavailable", http.StatusBadRequest)
		return
	}
	enabled, err = featureEnabled(r.Context(), a.db, "invitations")
	if err != nil || !enabled {
		_ = book.MarkUncertain(r.Context(), id, attempt)
		http.Error(w, "registration unavailable; contact an administrator", http.StatusServiceUnavailable)
		return
	}
	// An upstream timeout, rejection, invalid response, or local error is
	// ambiguous. Do not retry, release, or attach an existing account.
	userID, err := a.provision(r, username, email, password)
	if err != nil {
		_ = book.MarkUncertain(r.Context(), id, attempt)
		http.Error(w, "registration unavailable; contact an administrator", http.StatusServiceUnavailable)
		return
	}
	if err := book.ConfirmCreated(r.Context(), id, attempt, userID); err != nil {
		http.Error(w, "registration unavailable; contact an administrator", http.StatusServiceUnavailable)
		return
	}
	http.SetCookie(w, &http.Cookie{Name: inviteCookie, Path: "/-/plus/invite", Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode, MaxAge: -1})
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = io.WriteString(w, `<!doctype html><html lang="en"><title>Registration complete</title><p>Account created. <a href="/user/login">Sign in to Gitea</a>.</p></html>`)
}

func (a *authHandler) provision(r *http.Request, username, email, password string) (int64, error) {
	body, err := json.Marshal(struct {
		Username           string `json:"username"`
		Email              string `json:"email"`
		Password           string `json:"password"`
		MustChangePassword bool   `json:"must_change_password"`
		SendNotify         bool   `json:"send_notify"`
	}{username, email, password, false, false})
	if err != nil {
		return 0, errors.New("provisioning failed")
	}
	req, err := http.NewRequestWithContext(r.Context(), http.MethodPost, a.config.Upstream+"/api/v1/admin/users", bytes.NewReader(body))
	if err != nil {
		return 0, errors.New("provisioning failed")
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "token "+a.config.ProvisioningToken)
	resp, err := a.http.Do(req)
	if err != nil {
		return 0, errors.New("provisioning failed")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		return 0, errors.New("provisioning failed")
	}
	var user struct {
		ID      int64  `json:"id"`
		IsAdmin *bool  `json:"is_admin"`
		Login   string `json:"login"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&user); err != nil || user.ID <= 0 || user.IsAdmin == nil || *user.IsAdmin || !strings.EqualFold(user.Login, username) {
		return 0, errors.New("provisioning failed")
	}
	return user.ID, nil
}

func (a *authHandler) createInvite(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Content-Security-Policy", "default-src 'self'; object-src 'none'; base-uri 'none'; frame-ancestors 'none'; form-action 'self'")
	session, actor, ok := a.admin(r)
	enabled, err := featureEnabled(r.Context(), a.db, "invitations")
	if !ok || a.config.ProvisioningToken == "" || err != nil || !enabled {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if err := r.ParseForm(); err != nil || !auth.CheckCSRF(r, a.config.PublicOrigin, session.CSRFToken, r.PostForm.Get("csrf")) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	_, token, err := (invites.Store{DB: a.db}).Create(r.Context(), actor, 7*24*time.Hour)
	if err != nil {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return
	}
	tmpl, err := template.ParseFS(assets, "templates/admin.html")
	if err != nil {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = tmpl.Execute(w, adminData{CSRF: session.CSRFToken, InviteURL: a.config.PublicOrigin + "/-/plus/invite#" + token, InviteEnabled: true})
}
