package gitea

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestIdentityRequiresLiveStatus(t *testing.T) {
	for _, tc := range []struct {
		body string
		ok   bool
	}{
		{`{"id":1,"login":"alice","is_admin":true,"active":true,"prohibit_login":false}`, true},
		{`{"id":1,"login":"alice","is_admin":true,"active":false,"prohibit_login":false}`, false},
		{`{"id":1,"login":"alice","is_admin":true,"active":true,"prohibit_login":true}`, false},
		{`{"id":1,"login":"alice","active":true,"prohibit_login":false}`, false},
	} {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/api/v1/user" || r.Header.Get("Authorization") != "Bearer sample" {
				t.Error("incorrect identity request")
			}
			_, _ = w.Write([]byte(tc.body))
		}))
		c, err := NewPublicClient(s.URL)
		if err != nil {
			t.Fatal(err)
		}
		identity, err := c.Identity(context.Background(), "sample")
		s.Close()
		if (err == nil) != tc.ok || (tc.ok && !identity.IsAdmin) {
			t.Fatalf("identity %+v, error %v", identity, err)
		}
	}
}
