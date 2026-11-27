// Package gitea implements narrowly scoped access to Gitea APIs.
package gitea

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

var ErrNotPublic = errors.New("user absent or not provably public")

type Client struct {
	base *url.URL
	http *http.Client
}

type PublicUser struct {
	ID         int64     `json:"id"`
	Login      string    `json:"login"`
	Visibility string    `json:"visibility"`
	Created    time.Time `json:"created"`
	Email      string    `json:"email"`
	FullName   string    `json:"full_name"`
}

// NewPublicClient constructs an anonymous client. Redirects are not followed,
// including same-origin redirects, so visibility must be proven at the route.
func NewPublicClient(base string) (*Client, error) {
	u, err := url.Parse(base)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return nil, errors.New("invalid Gitea base origin")
	}
	return &Client{
		base: u,
		http: &http.Client{
			Timeout: 10 * time.Second,
			Transport: &http.Transport{
				Proxy: nil, DialContext: (&net.Dialer{Timeout: 5 * time.Second}).DialContext,
				MaxIdleConns: 20, MaxIdleConnsPerHost: 4, IdleConnTimeout: 30 * time.Second,
			},
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}, nil
}

// do retries safe reads on network errors, 429, and 5xx. Visibility must still
// be proven by a successful anonymous response; retries never bypass auth.
func (c *Client) do(req *http.Request) (*http.Response, error) {
	var resp *http.Response
	var err error
	for attempt := 0; attempt < 3; attempt++ {
		if attempt > 0 {
			select {
			case <-req.Context().Done():
				return nil, req.Context().Err()
			case <-time.After(time.Duration(attempt) * 500 * time.Millisecond):
			}
		}
		resp, err = c.http.Do(req.Clone(req.Context()))
		if err != nil {
			continue
		}
		if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500 {
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
			_ = resp.Body.Close()
			continue
		}
		return resp, nil
	}
	if err != nil {
		return nil, err
	}
	return resp, nil
}

// User returns an identity only when anonymous access explicitly proves a
// personal account is public. Upstream errors never fall back to credentials.
func (c *Client) User(ctx context.Context, login string) (PublicUser, error) {
	var result PublicUser
	if login == "" || len(login) > 255 || strings.ContainsAny(login, "/\\\x00") || login == "." || login == ".." {
		return result, ErrNotPublic
	}
	u := *c.base
	u.Path = "/api/v1/users/" + login
	u.RawPath = "/api/v1/users/" + url.PathEscape(login)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return result, ErrNotPublic
	}
	resp, err := c.do(req)
	if err != nil {
		return result, fmt.Errorf("public user lookup unavailable: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusUnauthorized || (resp.StatusCode >= 300 && resp.StatusCode < 400) {
		return result, ErrNotPublic
	}
	if resp.StatusCode != http.StatusOK {
		return result, fmt.Errorf("public user lookup failed: HTTP %s", strconv.Itoa(resp.StatusCode))
	}
	var raw struct {
		PublicUser
		Type string `json:"type"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&raw); err != nil {
		return result, errors.New("invalid public user response")
	}
	// Require the explicitly observed personal-account type. Missing or changed
	// fields fail closed rather than classifying organizations as people.
	if raw.ID <= 0 || raw.Login == "" || raw.Visibility != "public" || raw.Type != "User" {
		return result, ErrNotPublic
	}
	return raw.PublicUser, nil
}
