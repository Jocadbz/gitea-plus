package gitea

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
)

// Users discovers personal accounts anonymously. Visibility is checked again
// individually before their statistics are generated.
func (c *Client) Users(ctx context.Context) ([]PublicUser, error) {
	var users []PublicUser
	seen := make(map[int64]bool)
	for page := 1; ; page++ {
		u := *c.base
		u.Path = "/api/v1/users/search"
		q := u.Query()
		q.Set("page", strconv.Itoa(page))
		q.Set("limit", "50")
		u.RawQuery = q.Encode()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
		if err != nil {
			return nil, err
		}
		resp, err := c.http.Do(req)
		if err != nil {
			return nil, errors.New("user discovery unavailable")
		}
		if resp.StatusCode != http.StatusOK {
			resp.Body.Close()
			return nil, errors.New("user discovery unavailable")
		}
		var result struct {
			OK   bool `json:"ok"`
			Data []struct {
				PublicUser
				Type string `json:"type"`
			} `json:"data"`
		}
		err = json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&result)
		resp.Body.Close()
		if err != nil || !result.OK || result.Data == nil {
			return nil, errors.New("invalid user discovery response")
		}
		if len(result.Data) == 0 {
			return users, nil
		}
		for _, user := range result.Data {
			if user.ID <= 0 || user.Login == "" || seen[user.ID] {
				return nil, errors.New("invalid or repeated user in discovery")
			}
			seen[user.ID] = true
			if user.Type == "User" && user.Visibility == "public" {
				users = append(users, user.PublicUser)
			}
		}
	}
}
