package gitea

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"gitea-plus/internal/stats"
)

type CommitPage struct {
	Commits          []stats.Commit
	UnresolvedAuthor int
}

// Commits reads one bounded page from a public default branch without asking
// the server for file lists or verification payloads. It does not persist
// upstream messages, emails, or file names.
func (c *Client) Commits(ctx context.Context, login string, repo Repository, page, limit int) (CommitPage, error) {
	var result CommitPage
	if login == "" || repo.Name == "" || repo.DefaultBranch == "" || strings.ContainsAny(login+repo.Name, "/\\") || page < 1 || limit < 1 || limit > 50 {
		return result, errors.New("invalid commit request")
	}
	u := *c.base
	u.Path = "/api/v1/repos/" + login + "/" + repo.Name + "/commits"
	u.RawPath = "/api/v1/repos/" + url.PathEscape(login) + "/" + url.PathEscape(repo.Name) + "/commits"
	q := u.Query()
	q.Set("sha", repo.DefaultBranch)
	q.Set("page", strconv.Itoa(page))
	q.Set("limit", strconv.Itoa(limit))
	q.Set("stat", "true")
	q.Set("files", "false")
	q.Set("verification", "false")
	u.RawQuery = q.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return result, errors.New("invalid commit request")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return result, errors.New("commits unavailable")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return result, errors.New("commits unavailable")
	}
	var data []struct {
		SHA    string `json:"sha"`
		Author *struct {
			ID int64 `json:"id"`
		} `json:"author"`
		Commit struct {
			Author struct {
				Date  time.Time `json:"date"`
				Email string    `json:"email"`
				Name  string    `json:"name"`
			} `json:"author"`
		} `json:"commit"`
		Parents *[]json.RawMessage `json:"parents"`
		Stats   *struct {
			Additions *int64 `json:"additions"`
			Deletions *int64 `json:"deletions"`
		} `json:"stats"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&data); err != nil || data == nil {
		return result, errors.New("invalid commit response")
	}
	for _, item := range data {
		if item.SHA == "" || item.Commit.Author.Date.IsZero() {
			return CommitPage{}, errors.New("missing commit data")
		}
		fact := stats.Commit{SHA: item.SHA, AuthoredAt: item.Commit.Author.Date, AuthorEmail: item.Commit.Author.Email, AuthorName: item.Commit.Author.Name}
		if item.Author == nil || item.Author.ID <= 0 {
			result.UnresolvedAuthor++
		} else {
			fact.AuthorID = item.Author.ID
		}
		if item.Parents != nil {
			count := len(*item.Parents)
			fact.Parents = &count
		}
		if item.Stats != nil {
			fact.Additions = item.Stats.Additions
			fact.Deletions = item.Stats.Deletions
		}
		result.Commits = append(result.Commits, fact)
	}
	return result, nil
}
