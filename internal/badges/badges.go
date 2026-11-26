// Package badges evaluates versioned achievements from verified public facts.
package badges

import "time"

const RuleVersion = 1

type Facts struct {
	// Completeness must reflect upstream pagination and privacy validation.
	RepositoriesComplete bool
	RepositoryCount      int
	CommitsComplete      bool
	CommitCount          int
	LanguagesComplete    bool
	Languages            map[string]int64
	AccountCreated       time.Time
}

type Badge struct {
	Key         string `json:"key"`
	Title       string `json:"title"`
	Description string `json:"description"`
}

// Evaluate never awards a rule whose inputs are incomplete. The returned
// slice is ordered by catalog order; callers must independently verify that
// every source remains public before publishing the result.
func Evaluate(now time.Time, f Facts, enabled map[string]bool) []Badge {
	var result []Badge
	add := func(key, title, description string, earned bool) {
		if earned && (enabled == nil || enabled[key]) {
			result = append(result, Badge{Key: key, Title: title, Description: description})
		}
	}
	add("first-public-repo", "First public repository", "At least one eligible public repository.", f.RepositoriesComplete && f.RepositoryCount >= 1)
	add("first-commit", "First commit", "At least one qualifying public commit in the last 365 UTC days.", f.CommitsComplete && f.CommitCount >= 1)
	add("commits-100", "100 commits", "At least 100 qualifying public commits in the last 365 UTC days.", f.CommitsComplete && f.CommitCount >= 100)
	var total float64
	for _, count := range f.Languages {
		if count < 0 {
			f.LanguagesComplete = false
			break
		}
		total += float64(count)
	}
	languages := 0
	if total > 0 {
		for _, count := range f.Languages {
			if float64(count)/total >= 0.01 {
				languages++
			}
		}
	}
	add("polyglot", "Polyglot", "At least three languages each represent 1% of complete language bytes.", f.LanguagesComplete && languages >= 3)
	created := f.AccountCreated.UTC()
	add("one-year", "One year", "Account age is at least 365 days.", !created.IsZero() && !created.After(now) && !now.Before(created.Add(365*24*time.Hour)))
	return result
}
