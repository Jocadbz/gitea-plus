package gitea

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestUserFailsClosed(t *testing.T) {
	for _, tc := range []struct {
		body string
		ok   bool
	}{
		{`{"id":1,"login":"alice","visibility":"public","type":"User"}`, true},
		{`{"id":1,"login":"alice","visibility":"public","type":"Organization"}`, false},
		{`{"id":1,"login":"alice","visibility":"public"}`, false},
		{`{"id":1,"login":"alice","visibility":"private","type":"User"}`, false},
		{`{"id":1,"login":"alice"}`, false},
		{`{"id":0,"login":"alice","visibility":"public","type":"User"}`, false},
	} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != "" {
				t.Error("anonymous client sent credentials")
			}
			_, _ = w.Write([]byte(tc.body))
		}))
		client, err := NewPublicClient(server.URL)
		if err != nil {
			t.Fatal(err)
		}
		u, err := client.User(context.Background(), "alice")
		server.Close()
		if tc.ok && (err != nil || u.ID != 1) {
			t.Fatalf("expected public user, got %+v %v", u, err)
		}
		if !tc.ok && !errors.Is(err, ErrNotPublic) {
			t.Fatalf("expected private rejection, got %v", err)
		}
	}
}

func TestRetriesTransientFailures(t *testing.T) {
	var calls int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if calls < 3 {
			http.Error(w, "busy", http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write([]byte(`{"id":1,"login":"alice","visibility":"public","type":"User"}`))
	}))
	defer server.Close()
	client, err := NewPublicClient(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.User(context.Background(), "alice"); err != nil || calls != 3 {
		t.Fatalf("retry failed: calls=%d err=%v", calls, err)
	}
}
