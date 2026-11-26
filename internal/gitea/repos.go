package gitea

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

type Repository struct {
	ID            int64
	Name          string
	DefaultBranch string
	Empty         bool
}

type RepositoryList struct {
	Items    []Repository
	Complete bool
}

// Repositories returns only proven public owned non-fork, non-mirror
// repositories. A full page budget always means incomplete, even when the
// actual last page happens to be full. Callers must not publish aggregates
// from this data without independently revalidating visibility and branches.
func (c *Client) Repositories(ctx context.Context, user PublicUser, maxPages int) (RepositoryList, error) {
	result := RepositoryList{Items: []Repository{}}
	if user.ID <= 0 || user.Visibility != "public" || user.Login == "" || strings.ContainsAny(user.Login, "/\\") || maxPages < 1 || maxPages > 1000 {
		return result, errors.New("invalid repository discovery request")
	}
	for page := 1; page <= maxPages; page++ {
		u := *c.base
		u.Path = "/api/v1/users/" + user.Login + "/repos"
		u.RawPath = "/api/v1/users/" + url.PathEscape(user.Login) + "/repos"
		q := u.Query()
		q.Set("page", strconv.Itoa(page))
		q.Set("limit", "50")
		u.RawQuery = q.Encode()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
		if err != nil {
			return result, errors.New("invalid repository request")
		}
		resp, err := c.http.Do(req)
		if err != nil {
			return result, errors.New("repository discovery unavailable")
		}
		if resp.StatusCode != http.StatusOK {
			resp.Body.Close()
			return result, fmt.Errorf("repository discovery failed: HTTP %d", resp.StatusCode)
		}
		var repos []struct {
			ID            int64  `json:"id"`
			Name          string `json:"name"`
			DefaultBranch string `json:"default_branch"`
			Owner         struct {
				ID int64 `json:"id"`
			} `json:"owner"`
			Private  *bool `json:"private"`
			Internal *bool `json:"internal"`
			Fork     *bool `json:"fork"`
			Mirror   *bool `json:"mirror"`
			Empty    *bool `json:"empty"`
		}
		err = json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&repos)
		resp.Body.Close()
		if err != nil || repos == nil {
			return result, errors.New("invalid repository list")
		}
		if len(repos) == 0 {
			result.Complete = true
			return result, nil
		}
		for _, repo := range repos {
			if repo.ID <= 0 || repo.Name == "" || repo.Owner.ID != user.ID || repo.Private == nil || repo.Internal == nil || repo.Fork == nil || repo.Mirror == nil || repo.Empty == nil {
				return result, errors.New("incomplete repository visibility metadata")
			}
			if *repo.Private || *repo.Internal || *repo.Fork || *repo.Mirror || strings.EqualFold(repo.Name, ".profile") || strings.EqualFold(repo.Name, ".profile-private") {
				continue
			}
			if repo.DefaultBranch == "" && !*repo.Empty {
				return result, errors.New("missing default branch")
			}
			result.Items = append(result.Items, Repository{ID: repo.ID, Name: repo.Name, DefaultBranch: repo.DefaultBranch, Empty: *repo.Empty})
		}
	}
	return result, nil
}
