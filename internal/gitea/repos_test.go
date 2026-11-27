package gitea

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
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
	list, err := c.Repositories(context.Background(), user)
	if err != nil || !list.Complete || len(list.Items) != 1 || list.Items[0].Name != "code" {
		t.Fatalf("repositories %+v: %v", list, err)
	}
}

func TestRepositoryPaginationHasNoFixedPageLimit(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		page, _ := strconv.Atoi(r.URL.Query().Get("page"))
		if page > 105 {
			_, _ = w.Write([]byte(`[]`))
			return
		}
		_, _ = fmt.Fprintf(w, `[{"id":%d,"name":"repo%d","default_branch":"main","owner":{"id":1},"private":false,"internal":false,"fork":false,"mirror":false,"empty":false}]`, page, page)
	}))
	defer server.Close()
	c, err := NewPublicClient(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	list, err := c.Repositories(context.Background(), PublicUser{ID: 1, Login: "alice", Visibility: "public"})
	if err != nil || !list.Complete || len(list.Items) != 105 {
		t.Fatalf("pagination stopped early: %d, %v", len(list.Items), err)
	}
}
