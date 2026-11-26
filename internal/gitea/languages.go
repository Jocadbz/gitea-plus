package gitea

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
)

// Languages reads repository composition anonymously. The caller must prove
// repository visibility before and after using the result.
func (c *Client) Languages(ctx context.Context, login string, repo Repository) (map[string]int64, error) {
	if login == "" || repo.Name == "" || strings.ContainsAny(login, "/\\") || strings.ContainsAny(repo.Name, "/\\") {
		return nil, errors.New("invalid repository")
	}
	u := *c.base
	u.Path = "/api/v1/repos/" + login + "/" + repo.Name + "/languages"
	u.RawPath = "/api/v1/repos/" + url.PathEscape(login) + "/" + url.PathEscape(repo.Name) + "/languages"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, errors.New("invalid language request")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, errors.New("language data unavailable")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, errors.New("language data unavailable")
	}
	var values map[string]int64
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&values); err != nil || values == nil {
		return nil, errors.New("invalid language data")
	}
	for name, count := range values {
		if name == "" || count < 0 {
			return nil, errors.New("invalid language data")
		}
	}
	return values, nil
}
