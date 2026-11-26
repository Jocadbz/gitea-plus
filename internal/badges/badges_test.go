package badges

import (
	"testing"
	"time"
)

func TestEvaluateBoundariesAndPartialInputs(t *testing.T) {
	now := time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)
	f := Facts{
		RepositoriesComplete: true, RepositoryCount: 1,
		CommitsComplete: true, CommitCount: 100,
		LanguagesComplete: true, Languages: map[string]int64{"Go": 98, "C": 1, "Rust": 1},
		AccountCreated: now.Add(-365 * 24 * time.Hour),
	}
	if got := Evaluate(now, f, nil); len(got) != 5 {
		t.Fatalf("expected five badges: %+v", got)
	}
	f.CommitsComplete = false
	f.LanguagesComplete = false
	if got := Evaluate(now, f, nil); len(got) != 2 {
		t.Fatalf("partial inputs must suppress dependent badges: %+v", got)
	}
	if got := Evaluate(now, f, map[string]bool{"one-year": true}); len(got) != 1 || got[0].Key != "one-year" {
		t.Fatalf("disabled rules should be suppressed: %+v", got)
	}
	f.AccountCreated = now.Add(time.Second)
	if got := Evaluate(now, f, map[string]bool{"one-year": true}); len(got) != 0 {
		t.Fatalf("future accounts must not earn badges: %+v", got)
	}
}
