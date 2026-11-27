package gitea

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
)

var fullObjectID = regexp.MustCompile(`^(?:[0-9a-f]{40}|[0-9a-f]{64})$`)

// LinkedAuthor resolves an author using Gitea's own account mapping, including
// secondary emails. A zero ID means the API successfully reported no account.
func (c *Client) LinkedAuthor(ctx context.Context, login string, repo Repository, sha string) (int64, error) {
	if !fullObjectID.MatchString(sha) || login == "" || repo.Name == "" || strings.ContainsAny(login+repo.Name, "/\\") {
		return 0, fmt.Errorf("invalid commit identity request")
	}
	u := *c.base
	u.Path = "/api/v1/repos/" + login + "/" + repo.Name + "/git/commits/" + sha
	u.RawPath = "/api/v1/repos/" + url.PathEscape(login) + "/" + url.PathEscape(repo.Name) + "/git/commits/" + sha
	q := u.Query()
	q.Set("stat", "false")
	q.Set("files", "false")
	q.Set("verification", "false")
	u.RawQuery = q.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return 0, err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("commit identity HTTP %d", resp.StatusCode)
	}
	var data struct {
		SHA    string `json:"sha"`
		Author *struct {
			ID int64 `json:"id"`
		} `json:"author"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&data); err != nil {
		return 0, err
	}
	if data.SHA != sha {
		return 0, fmt.Errorf("commit identity response mismatch")
	}
	if data.Author == nil {
		return 0, nil
	}
	return data.Author.ID, nil
}

// Head obtains only the default branch tip; no diff calculation.
func (c *Client) Head(ctx context.Context, login string, repo Repository) (string, error) {
	u := *c.base
	u.Path = "/api/v1/repos/" + login + "/" + repo.Name + "/commits"
	u.RawPath = "/api/v1/repos/" + url.PathEscape(login) + "/" + url.PathEscape(repo.Name) + "/commits"
	q := u.Query()
	q.Set("sha", repo.DefaultBranch)
	q.Set("page", "1")
	q.Set("limit", "1")
	q.Set("stat", "false")
	q.Set("files", "false")
	q.Set("verification", "false")
	u.RawQuery = q.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return "", err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("head HTTP %d", resp.StatusCode)
	}
	var data []struct {
		SHA string `json:"sha"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&data); err != nil {
		return "", err
	}
	if len(data) != 1 || data[0].SHA == "" {
		return "", fmt.Errorf("missing repository head")
	}
	return data[0].SHA, nil
}
