package stats

import (
	"testing"
	"time"
)

func TestActivityBoundariesAndDedupe(t *testing.T) {
	now := time.Date(2024, 3, 1, 12, 0, 0, 0, time.UTC)
	parent := 1
	merge := 2
	add, del := int64(5), int64(2)
	commits := []Commit{
		{SHA: "a", AuthorID: 1, AuthoredAt: now.AddDate(0, 0, -1), Parents: &parent, Additions: &add, Deletions: &del},
		{SHA: "a", AuthorID: 1, AuthoredAt: now.AddDate(0, 0, -1), Parents: &parent, Additions: &add, Deletions: &del},
		{SHA: "b", AuthorID: 1, AuthoredAt: now, Parents: &merge},
		{SHA: "c", AuthorID: 1, AuthoredAt: now, Parents: nil},
		{SHA: "d", AuthorID: 2, AuthoredAt: now},
		{SHA: "e", AuthorID: 1, AuthoredAt: now.Add(time.Hour)},
		{SHA: "f", AuthorID: 1, AuthoredAt: now.AddDate(0, 0, -365)},
	}
	got := CalculateActivity(now, 1, commits)
	if len(got.Days) != 365 || got.Total != 3 || got.MissingDiffStats != 1 {
		t.Fatalf("unexpected result: %+v", got)
	}
	if got.Days[363].Date != "2024-02-29" || got.Days[363].Count != 1 || got.Days[364].Count != 2 {
		t.Fatalf("incorrect leap-day counts: %+v", got.Days[363:])
	}
	last := got.Weeks[len(got.Weeks)-1]
	if last.Start != "2024-02-26" || last.Additions != 5 || last.Deletions != 2 {
		t.Fatalf("incorrect week: %+v", last)
	}
}

func TestLanguages(t *testing.T) {
	items, total := Languages(map[string]int64{"Go": 300, "C": 100, "Empty": 0})
	if total != 400 || len(items) != 2 || items[0].Name != "Go" || items[0].Percent != 75 {
		t.Fatalf("unexpected result: %+v %d", items, total)
	}
	items, total = Languages(nil)
	if len(items) != 0 || total != 0 {
		t.Fatalf("empty result: %+v %d", items, total)
	}
}
