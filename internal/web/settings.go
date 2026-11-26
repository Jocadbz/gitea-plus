package web

import (
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"

	"gitea-plus/internal/auth"
	"gitea-plus/internal/profiles"
)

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
			Accent        *string `json:"accent"`
			StatsVisible  *bool   `json:"stats_visible"`
			BadgesVisible *bool   `json:"badges_visible"`
			Version       *int64  `json:"version"`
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
		if input.Version == nil || *input.Version <= 0 || input.StatsVisible == nil || input.BadgesVisible == nil || (input.Accent != nil && !profiles.ValidAccent(*input.Accent)) {
			http.Error(w, "invalid settings", http.StatusUnprocessableEntity)
			return
		}
		updated, err := (profiles.SettingsStore{DB: a.db}).Update(r.Context(), profiles.Settings{
			UserID: identity.ID, Accent: input.Accent, StatsVisible: *input.StatsVisible,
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
