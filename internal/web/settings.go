package web

import (
	"encoding/json"
	"errors"
	"html/template"
	"io"
	"mime"
	"net/http"
	"strconv"

	"gitea-plus/internal/auth"
	"gitea-plus/internal/profiles"
)

func (a *authHandler) settingsPage(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Content-Security-Policy", "default-src 'self'; object-src 'none'; base-uri 'none'; frame-ancestors 'none'; form-action 'self'")
	session, identity, err := a.authenticate(r)
	if err != nil {
		http.Redirect(w, r, "/-/plus/auth/login?return=/-/plus/settings", http.StatusSeeOther)
		return
	}
	settings, err := (profiles.SettingsStore{DB: a.db}).Ensure(r.Context(), identity.ID)
	if err != nil {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return
	}
	tmpl, err := template.ParseFS(assets, "templates/settings.html")
	if err != nil {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return
	}
	accent := ""
	if settings.Accent != nil {
		accent = *settings.Accent
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = tmpl.Execute(w, struct {
		Login         string
		Accent        string
		StatsVisible  bool
		BadgesVisible bool
		CSRF          string
		Version       int64
	}{identity.Login, accent, settings.StatsVisible, settings.BadgesVisible, session.CSRFToken, settings.Version})
}

func (a *authHandler) settingsForm(w http.ResponseWriter, r *http.Request) {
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
	version, err := strconv.ParseInt(r.PostForm.Get("version"), 10, 64)
	value := r.PostForm.Get("accent")
	var accent *string
	if value != "" {
		accent = &value
	}
	if err != nil || version <= 0 || (accent != nil && !profiles.ValidAccent(*accent)) {
		http.Error(w, "invalid settings", http.StatusUnprocessableEntity)
		return
	}
	_, err = (profiles.SettingsStore{DB: a.db}).Update(r.Context(), profiles.Settings{
		UserID: identity.ID, Accent: accent, StatsVisible: r.PostForm.Get("stats_visible") == "on",
		BadgesVisible: r.PostForm.Get("badges_visible") == "on", Version: version,
	})
	if errors.Is(err, profiles.ErrConflict) {
		http.Error(w, "settings conflict", http.StatusConflict)
		return
	}
	if err != nil {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return
	}
	http.Redirect(w, r, "/-/plus/settings", http.StatusSeeOther)
}

type settingsDTO struct {
	Accent        *string `json:"accent"`
	StatsVisible  bool    `json:"stats_visible"`
	BadgesVisible bool    `json:"badges_visible"`
	Version       int64   `json:"version"`
}

func settingsResponse(p profiles.Settings) settingsDTO {
	return settingsDTO{Accent: p.Accent, StatsVisible: p.StatsVisible, BadgesVisible: p.BadgesVisible, Version: p.Version}
}

func (a *authHandler) settings(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	session, identity, err := a.authenticate(r)
	if err != nil {
		http.Error(w, "authentication required", http.StatusUnauthorized)
		return
	}
	if r.Method == http.MethodPatch {
		if !auth.CheckCSRF(r, a.config.PublicOrigin, session.CSRFToken, r.Header.Get("X-CSRF-Token")) {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		contentType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err != nil || contentType != "application/json" {
			http.Error(w, "JSON required", http.StatusUnsupportedMediaType)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 4096)
		var input struct {
			Accent        json.RawMessage `json:"accent"`
			StatsVisible  *bool           `json:"stats_visible"`
			BadgesVisible *bool           `json:"badges_visible"`
			Version       *int64          `json:"version"`
		}
		decoder := json.NewDecoder(r.Body)
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&input); err != nil {
			http.Error(w, "invalid settings", http.StatusBadRequest)
			return
		}
		if err := decoder.Decode(&struct{}{}); err != io.EOF {
			http.Error(w, "invalid settings", http.StatusBadRequest)
			return
		}
		var accent *string
		if len(input.Accent) == 0 || json.Unmarshal(input.Accent, &accent) != nil || input.Version == nil || *input.Version <= 0 || input.StatsVisible == nil || input.BadgesVisible == nil || (accent != nil && !profiles.ValidAccent(*accent)) {
			http.Error(w, "invalid settings", http.StatusUnprocessableEntity)
			return
		}
		updated, err := (profiles.SettingsStore{DB: a.db}).Update(r.Context(), profiles.Settings{
			UserID: identity.ID, Accent: accent, StatsVisible: *input.StatsVisible,
			BadgesVisible: *input.BadgesVisible, Version: *input.Version,
		})
		if errors.Is(err, profiles.ErrConflict) {
			http.Error(w, "settings conflict", http.StatusConflict)
			return
		}
		if err != nil {
			http.Error(w, "unavailable", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(settingsResponse(updated))
		return
	}
	settings, err := (profiles.SettingsStore{DB: a.db}).Ensure(r.Context(), identity.ID)
	if err != nil {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(settingsResponse(settings))
}
