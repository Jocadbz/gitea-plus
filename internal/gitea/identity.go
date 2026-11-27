package gitea

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
)

// Identity is returned only by an authenticated identity request; callers
// must not use anonymous user data to decide authorization.
type Identity struct {
	ID            int64
	Login         string
	Active        bool
	ProhibitLogin bool
}

// Identity fetches fresh account and role information using a user OAuth
// access token. This method must never be called with a provisioning token.
func (c *Client) Identity(ctx context.Context, accessToken string) (Identity, error) {
	var result Identity
	if accessToken == "" {
		return result, errors.New("missing OAuth access token")
	}
	u := *c.base
	u.Path = "/api/v1/user"
	u.RawPath = ""
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return result, errors.New("invalid identity request")
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	resp, err := c.http.Do(req)
	if err != nil {
		// Avoid including request URLs or credentials in upstream errors.
		return result, errors.New("identity provider unavailable")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return result, fmt.Errorf("identity provider rejected request: HTTP %d", resp.StatusCode)
	}
	var raw struct {
		ID            int64  `json:"id"`
		Login         string `json:"login"`
		Active        *bool  `json:"active"`
		ProhibitLogin *bool  `json:"prohibit_login"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&raw); err != nil {
		return result, errors.New("invalid identity response")
	}
	if raw.ID <= 0 || raw.Login == "" || raw.Active == nil || raw.ProhibitLogin == nil || !*raw.Active || *raw.ProhibitLogin {
		return result, errors.New("identity unavailable or inactive")
	}
	return Identity{ID: raw.ID, Login: raw.Login, Active: *raw.Active, ProhibitLogin: *raw.ProhibitLogin}, nil
}

// VerifiedEmails returns only addresses the authenticated Gitea account has
// verified. Callers must not expose them in public responses or logs.
func (c *Client) VerifiedEmails(ctx context.Context, accessToken string) ([]string, error) {
	if accessToken == "" {
		return nil, errors.New("missing OAuth access token")
	}
	u := *c.base
	u.Path = "/api/v1/user/emails"
	u.RawPath = ""
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, errors.New("invalid email request")
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, errors.New("account emails unavailable")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, errors.New("account emails unavailable")
	}
	var values []struct {
		Email    string `json:"email"`
		Verified bool   `json:"verified"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&values); err != nil || values == nil {
		return nil, errors.New("invalid account emails")
	}
	emails := make([]string, 0, len(values))
	for _, value := range values {
		if value.Verified && value.Email != "" {
			emails = append(emails, value.Email)
		}
	}
	return emails, nil
}
