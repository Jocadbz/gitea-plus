package gitea

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRepositoriesPagingAndVisibility(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("page") == "1" {
			_, _ = w.Write([]byte(`[{"id":2,"name":"code","default_branch":"main","owner":{"id":1},"private":false,"internal":false,"fork":false,"mirror":false,"empty":false},{"id":3,"name":"fork","default_branch":"main","owner":{"id":1},"private":false,"internal":false,"fork":true,"mirror":false,"empty":false}]`))
		} else {
			_, _ = w.Write([]byte(`[]`))
		}
	}))
	defer server.Close()
	c, err := NewPublicClient(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	user := PublicUser{ID: 1, Login: "alice", Visibility: "public"}
	list, err := c.Repositories(context.Background(), user, 2)
	if err != nil || !list.Complete || len(list.Items) != 1 || list.Items[0].Name != "code" {
		t.Fatalf("repositories %+v: %v", list, err)
	}
	list, err = c.Repositories(context.Background(), user, 1)
	if err != nil || list.Complete {
		t.Fatalf("budget truncation not reported: %+v %v", list, err)
	}
}
