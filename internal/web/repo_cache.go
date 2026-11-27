package web

import (
	"sync"
	"time"

	"gitea-plus/internal/stats"
)

// repoCache retains public commit facts in memory for incremental refreshes.
// Email addresses are replaced with keyed hashes before entries are stored.
type repoCache struct {
	mu    sync.Mutex
	items map[int64]cachedRepo
	facts int
}

type cachedRepo struct {
	ownerID       int64
	branch, head  string
	maxPages      int
	commits       []stats.Commit
	unresolved    int
	complete      bool
	languages     map[string]int64
	languageError bool
	created       time.Time
}

func (c *repoCache) get(repoID, ownerID int64, branch, head string, maxPages int) (cachedRepo, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	entry, ok := c.items[repoID]
	if !ok || entry.ownerID != ownerID || entry.branch != branch || entry.head != head || entry.maxPages != maxPages || time.Since(entry.created) > 24*time.Hour {
		return cachedRepo{}, false
	}
	return entry, true
}

func (c *repoCache) put(repoID int64, entry cachedRepo) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.items == nil {
		c.items = make(map[int64]cachedRepo)
	}
	if old, ok := c.items[repoID]; ok {
		c.facts -= len(old.commits)
		delete(c.items, repoID)
	}
	if len(c.items) >= 500 || c.facts+len(entry.commits) > 100_000 {
		for id, old := range c.items {
			if time.Since(old.created) > time.Hour {
				c.facts -= len(old.commits)
				delete(c.items, id)
			}
		}
	}
	if len(c.items) < 500 && c.facts+len(entry.commits) <= 100_000 {
		c.items[repoID] = entry
		c.facts += len(entry.commits)
	}
}
