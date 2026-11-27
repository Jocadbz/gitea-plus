package web

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"gitea-plus/internal/auth"
	"gitea-plus/internal/gitea"
	"gitea-plus/internal/profiles"
)

func (a *authHandler) banner(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	session, identity, err := a.authenticate(r)
	if err != nil {
		http.Error(w, "authentication required", http.StatusUnauthorized)
		return
	}
	enabled, err := featureEnabled(r.Context(), a.db, "banners")
	if err != nil || !enabled {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return
	}
	if r.Method == http.MethodDelete || r.URL.Path == "/-/plus/banner/remove" {
		csrf := r.Header.Get("X-CSRF-Token")
		if r.Method == http.MethodPost {
			r.Body = http.MaxBytesReader(w, r.Body, 4096)
			if err := r.ParseForm(); err != nil {
				http.Error(w, "invalid request", http.StatusBadRequest)
				return
			}
			csrf = r.PostForm.Get("csrf")
		}
		if !auth.CheckCSRF(r, a.config.PublicOrigin, session.CSRFToken, csrf) {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		if _, err := a.db.ExecContext(r.Context(), `DELETE FROM banners WHERE user_id=?`, identity.ID); err != nil {
			http.Error(w, "unavailable", http.StatusServiceUnavailable)
			return
		}
		if r.Method == http.MethodPost {
			http.Redirect(w, r, "/-/plus/settings", http.StatusSeeOther)
		} else {
			w.WriteHeader(http.StatusNoContent)
		}
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, profiles.MaxImageBytes+(64<<10))
	if err := r.ParseMultipartForm(64 << 10); err != nil {
		http.Error(w, "invalid image", http.StatusBadRequest)
		return
	}
	defer r.MultipartForm.RemoveAll()
	csrf := r.Header.Get("X-CSRF-Token")
	if csrf == "" {
		csrf = r.FormValue("csrf")
	}
	if !auth.CheckCSRF(r, a.config.PublicOrigin, session.CSRFToken, csrf) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	alt := strings.TrimSpace(r.FormValue("alt"))
	if !utf8.ValidString(alt) || utf8.RuneCountInString(alt) > 200 || strings.ContainsAny(alt, "\x00\r\n") {
		http.Error(w, "invalid alt text", http.StatusUnprocessableEntity)
		return
	}
	file, _, err := r.FormFile("image")
	if err != nil {
		http.Error(w, "image required", http.StatusBadRequest)
		return
	}
	defer file.Close()
	image, err := profiles.SanitizeBanner(file)
	if err != nil {
		http.Error(w, "invalid image", http.StatusUnprocessableEntity)
		return
	}
	raw := make([]byte, 16)
	if _, err := rand.Read(raw); err != nil {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return
	}
	_, err = a.db.ExecContext(r.Context(), `INSERT INTO banners(user_id,revision,mime,image,alt,updated_at) VALUES(?,?,?,?,?,?)
		ON CONFLICT(user_id) DO UPDATE SET revision=excluded.revision,mime=excluded.mime,image=excluded.image,alt=excluded.alt,updated_at=excluded.updated_at`,
		identity.ID, hex.EncodeToString(raw), image.MIME, image.Data, alt, time.Now().UTC().Unix())
	if err != nil {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return
	}
	http.Redirect(w, r, "/-/plus/settings", http.StatusSeeOther)
}

func publicBanner(db *sql.DB, upstream *gitea.Client) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		enabled, err := featureEnabled(r.Context(), db, "banners")
		if err != nil || !enabled {
			http.NotFound(w, r)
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
		var mime string
		var image []byte
		err = db.QueryRowContext(r.Context(), `SELECT mime,image FROM banners WHERE user_id=? AND revision=?`, user.ID, r.PathValue("revision")).Scan(&mime, &image)
		if errors.Is(err, sql.ErrNoRows) {
			http.NotFound(w, r)
			return
		}
		if err != nil {
			http.Error(w, "unavailable", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", mime)
		_, _ = w.Write(image)
	}
}
