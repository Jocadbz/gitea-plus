// Package stats computes public aggregate metrics from already verified facts.
// It does not perform upstream discovery or decide repository visibility.
package stats

import (
	"math"
	"sort"
	"time"
)

type Commit struct {
	SHA             string
	AuthorID        int64
	AuthorEmail     string
	AuthorEmailHash []byte
	AuthorName      string
	AuthoredAt      time.Time
	Parents         *int
	Additions       *int64
	Deletions       *int64
}

type Day struct {
	Date  string `json:"date"`
	Count int    `json:"count"`
}

type Week struct {
	Start     string `json:"start"`
	Additions int64  `json:"additions"`
	Deletions int64  `json:"deletions"`
}

type Activity struct {
	Days             []Day  `json:"days"`
	Weeks            []Week `json:"weeks"`
	Total            int    `json:"total"`
	MissingDiffStats int    `json:"missing_diff_stats"`
}

func utcDay(t time.Time) time.Time {
	t = t.UTC()
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

func monday(t time.Time) time.Time {
	return t.AddDate(0, 0, -(int(t.Weekday())+6)%7)
}

// CalculateActivity expects reachable, eligible public facts. Missing parent
// counts or diff statistics are recorded as incomplete, never treated as zero.
func CalculateActivity(now time.Time, userID int64, commits []Commit) Activity {
	end := utcDay(now)
	start := end.AddDate(0, 0, -364)
	out := Activity{Days: make([]Day, 365)}
	for i := range out.Days {
		out.Days[i].Date = start.AddDate(0, 0, i).Format(time.DateOnly)
	}
	firstWeek := monday(start)
	for d := firstWeek; !d.After(end); d = d.AddDate(0, 0, 7) {
		out.Weeks = append(out.Weeks, Week{Start: d.Format(time.DateOnly)})
	}
	seen := make(map[string]struct{})
	for _, c := range commits {
		if c.SHA == "" || c.AuthorID != userID || c.AuthoredAt.IsZero() || c.AuthoredAt.After(now) {
			continue
		}
		day := utcDay(c.AuthoredAt)
		if day.Before(start) || day.After(end) {
			continue
		}
		if _, ok := seen[c.SHA]; ok {
			continue
		}
		seen[c.SHA] = struct{}{}
		dayIndex := int(day.Sub(start).Hours() / 24)
		weekIndex := int(monday(day).Sub(firstWeek).Hours() / (24 * 7))
		out.Days[dayIndex].Count++
		out.Total++
		if c.Parents == nil {
			out.MissingDiffStats++
			continue
		}
		if *c.Parents > 1 {
			continue
		}
		if c.Additions == nil || c.Deletions == nil || *c.Additions < 0 || *c.Deletions < 0 {
			out.MissingDiffStats++
			continue
		}
		out.Weeks[weekIndex].Additions += *c.Additions
		out.Weeks[weekIndex].Deletions += *c.Deletions
	}
	return out
}

type Language struct {
	Name    string  `json:"name"`
	Bytes   int64   `json:"bytes"`
	Percent float64 `json:"percent"`
}

// Languages returns a stable top-seven breakdown and Other. Inputs must be
// complete, nonnegative language byte totals from eligible repositories.
// Invalid or overflowing values return no result, not a misleading partial sum.
func Languages(totals map[string]int64) ([]Language, int64) {
	var all []Language
	var total int64
	for name, count := range totals {
		if name == "" || count < 0 || count > math.MaxInt64-total {
			return nil, 0
		}
		if count == 0 {
			continue
		}
		total += count
		all = append(all, Language{Name: name, Bytes: count})
	}
	sort.Slice(all, func(i, j int) bool {
		if all[i].Bytes != all[j].Bytes {
			return all[i].Bytes > all[j].Bytes
		}
		return all[i].Name < all[j].Name
	})
	if len(all) > 7 {
		var other int64
		for _, item := range all[7:] {
			other += item.Bytes
		}
		all = append(all[:7], Language{Name: "Other", Bytes: other})
	}
	for i := range all {
		all[i].Percent = math.Round(float64(all[i].Bytes)/float64(total)*10000) / 100
	}
	return all, total
}
