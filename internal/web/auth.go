package web

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"gitea-plus/internal/auth"
	"gitea-plus/internal/gitea"
	"gitea-plus/internal/store"
)

const preCookie = "gp_oauth_binding"

// OAuthConfig must contain values from the operator's trusted configuration.
type OAuthConfig struct {
	PublicOrigin string
	Upstream     string
	ClientID     string
	ClientSecret string
	Key          []byte
}

type authHandler struct {
	config   OAuthConfig
	db       *sql.DB
	upstream *gitea.Client
	states   auth.OAuthStates
	sessions auth.Sessions
	vault    auth.TokenVault
	http     *http.Client
}

func newAuthHandler(db *sql.DB, upstream *gitea.Client, cfg OAuthConfig) (*authHandler, error) {
	if db == nil || upstream == nil || cfg.ClientID == "" || cfg.ClientSecret == "" || len(cfg.Key) != 32 {
		return nil, errors.New("incomplete OAuth configuration")
	}
	return &authHandler{
		config: cfg, db: db, upstream: upstream,
		states:   auth.OAuthStates{DB: db, Key: cfg.Key},
		sessions: auth.Sessions{DB: db, Idle: 12 * time.Hour, Absolute: 7 * 24 * time.Hour},
		vault:    auth.TokenVault{DB: db, Key: cfg.Key},
		http: &http.Client{
			Timeout:       10 * time.Second,
			Transport:     &http.Transport{Proxy: nil, DialContext: (&net.Dialer{Timeout: 5 * time.Second}).DialContext},
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}, nil
}

func (a *authHandler) login(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	returnPath := r.URL.Query().Get("return")
	if returnPath == "" {
		returnPath = "/-/plus/settings"
	}
	if !auth.SafeReturnPath(returnPath) {
		http.Error(w, "invalid return path", http.StatusBadRequest)
		return
	}
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return
	}
	binding := base64.RawURLEncoding.EncodeToString(b)
	state, challenge, err := a.states.Begin(r.Context(), binding, returnPath)
	if err != nil {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return
	}
	http.SetCookie(w, &http.Cookie{Name: preCookie, Value: binding, Path: "/-/plus/auth/", Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode, MaxAge: 600})
	q := url.Values{
		"client_id": {a.config.ClientID}, "redirect_uri": {a.config.PublicOrigin + "/-/plus/auth/callback"},
		"response_type": {"code"}, "state": {state}, "code_challenge": {challenge}, "code_challenge_method": {"S256"},
		"scope": {"read:user"},
	}
	http.Redirect(w, r, a.config.PublicOrigin+"/login/oauth/authorize?"+q.Encode(), http.StatusFound)
}

func (a *authHandler) callback(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	cookie, err := r.Cookie(preCookie)
	if err != nil {
		http.Error(w, "invalid authorization", http.StatusBadRequest)
		return
	}
	http.SetCookie(w, &http.Cookie{Name: preCookie, Path: "/-/plus/auth/", Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode, MaxAge: -1})
	verifier, returnPath, err := a.states.Consume(r.Context(), r.URL.Query().Get("state"), cookie.Value)
	code := r.URL.Query().Get("code")
	if err != nil || code == "" || len(code) > 4096 {
		http.Error(w, "invalid authorization", http.StatusBadRequest)
		return
	}
	token, err := a.exchange(r.Context(), code, verifier)
	if err != nil {
		http.Error(w, "authorization unavailable", http.StatusServiceUnavailable)
		return
	}
	identity, err := a.upstream.Identity(r.Context(), token)
	if err != nil {
		http.Error(w, "authorization unavailable", http.StatusServiceUnavailable)
		return
	}
	if err := store.UpsertUser(r.Context(), a.db, identity.ID, identity.Login, nil); err != nil {
		http.Error(w, "authorization unavailable", http.StatusServiceUnavailable)
		return
	}
	// Refresh verified account emails without storing the addresses themselves.
	// A failed lookup clears stale verified hashes but does not block login.
	emails, emailErr := a.upstream.VerifiedEmails(r.Context(), token)
	tx, err := a.db.BeginTx(r.Context(), nil)
	if err != nil {
		http.Error(w, "authorization unavailable", http.StatusServiceUnavailable)
		return
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(r.Context(), `DELETE FROM author_email_hashes WHERE user_id=? AND source='verified'`, identity.ID); err != nil {
		http.Error(w, "authorization unavailable", http.StatusServiceUnavailable)
		return
	}
	if emailErr == nil {
		for _, email := range emails {
			if _, err := tx.ExecContext(r.Context(), `INSERT OR IGNORE INTO author_email_hashes(user_id,email_hash,source) VALUES(?,?,'verified')`, identity.ID, auth.EmailHash(a.config.Key, email)); err != nil {
				http.Error(w, "authorization unavailable", http.StatusServiceUnavailable)
				return
			}
		}
	}
	if err := tx.Commit(); err != nil {
		http.Error(w, "authorization unavailable", http.StatusServiceUnavailable)
		return
	}
	sessionToken, _, err := a.sessions.Create(r.Context(), identity.ID)
	if err != nil {
		http.Error(w, "authorization unavailable", http.StatusServiceUnavailable)
		return
	}
	if err := a.vault.Put(r.Context(), sessionToken, token); err != nil {
		_ = a.sessions.Revoke(r.Context(), sessionToken)
		http.Error(w, "authorization unavailable", http.StatusServiceUnavailable)
		return
	}
	if old, err := r.Cookie(auth.CookieName); err == nil {
		_ = a.sessions.Revoke(r.Context(), old.Value)
	}
	http.SetCookie(w, auth.Cookie(sessionToken, 7*24*60*60))
	http.Redirect(w, r, returnPath, http.StatusSeeOther)
}

func (a *authHandler) exchange(ctx context.Context, code, verifier string) (string, error) {
	values := url.Values{
		"grant_type": {"authorization_code"}, "code": {code}, "code_verifier": {verifier},
		"redirect_uri": {a.config.PublicOrigin + "/-/plus/auth/callback"},
		"client_id":    {a.config.ClientID}, "client_secret": {a.config.ClientSecret},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, a.config.Upstream+"/login/oauth/access_token", strings.NewReader(values.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	resp, err := a.http.Do(req)
	if err != nil {
		return "", errors.New("token exchange unavailable")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", errors.New("token exchange rejected")
	}
	var result struct {
		AccessToken string `json:"access_token"`
		TokenType   string `json:"token_type"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&result); err != nil || result.AccessToken == "" || !strings.EqualFold(result.TokenType, "bearer") {
		return "", errors.New("invalid token response")
	}
	return result.AccessToken, nil
}

// authenticate revalidates the account with Gitea and fails closed if the
// token, account, or upstream is unavailable.
func (a *authHandler) authenticate(r *http.Request) (auth.Session, gitea.Identity, error) {
	cookie, err := r.Cookie(auth.CookieName)
	if err != nil {
		return auth.Session{}, gitea.Identity{}, auth.ErrUnauthenticated
	}
	session, err := a.sessions.Get(r.Context(), cookie.Value)
	if err != nil {
		return auth.Session{}, gitea.Identity{}, auth.ErrUnauthenticated
	}
	token, err := a.vault.Get(r.Context(), cookie.Value)
	if err != nil {
		return auth.Session{}, gitea.Identity{}, auth.ErrUnauthenticated
	}
	identity, err := a.upstream.Identity(r.Context(), token)
	if err != nil || identity.ID != session.UserID {
		return auth.Session{}, gitea.Identity{}, auth.ErrUnauthenticated
	}
	return session, identity, nil
}

func (a *authHandler) me(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	session, identity, err := a.authenticate(r)
	if err != nil {
		http.Error(w, "authentication required", http.StatusUnauthorized)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(struct {
		ID        int64  `json:"id"`
		Login     string `json:"login"`
		CSRFToken string `json:"csrf_token"`
	}{identity.ID, identity.Login, session.CSRFToken})
}

func (a *authHandler) logout(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	cookie, err := r.Cookie(auth.CookieName)
	if err != nil {
		http.Error(w, "authentication required", http.StatusUnauthorized)
		return
	}
	session, err := a.sessions.Get(r.Context(), cookie.Value)
	if err != nil {
		http.Error(w, "authentication required", http.StatusUnauthorized)
		return
	}
	csrf := r.Header.Get("X-CSRF-Token")
	isForm := csrf == ""
	if isForm {
		r.Body = http.MaxBytesReader(w, r.Body, 4096)
		if err := r.ParseForm(); err != nil {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		csrf = r.PostForm.Get("csrf")
	}
	if !auth.CheckCSRF(r, a.config.PublicOrigin, session.CSRFToken, csrf) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	if err := a.sessions.Revoke(r.Context(), cookie.Value); err != nil {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return
	}
	http.SetCookie(w, auth.Cookie("", -1))
	if isForm {
		http.Redirect(w, r, "/", http.StatusSeeOther)
	} else {
		w.WriteHeader(http.StatusNoContent)
	}
}
