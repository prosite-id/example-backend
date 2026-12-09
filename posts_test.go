package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func testStore() *postStore {
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	past, future := now.Add(-time.Hour), now.Add(time.Hour)
	return &postStore{
		now: func() time.Time { return now },
		posts: []Post{
			{ID: "pub", Title: "A", Author: "ani", PublishedAt: &past},
			{ID: "draft", Title: "B", Author: "ani"},
			{ID: "sched", Title: "C", Author: "ani", PublishedAt: &future},
		},
	}
}

func do(s *postStore, path, user string) *httptest.ResponseRecorder {
	mux := http.NewServeMux()
	s.register(mux)
	req := httptest.NewRequest(http.MethodGet, path, nil)
	if user != "" {
		req.Header.Set("X-User", user)
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

func TestListHidesUnpublishedFromOthers(t *testing.T) {
	for _, user := range []string{"", "budi"} {
		body := do(testStore(), "/posts", user).Body.String()
		if !strings.Contains(body, `"pub"`) || strings.Contains(body, `"draft"`) || strings.Contains(body, `"sched"`) {
			t.Fatalf("user %q: unexpected body %s", user, body)
		}
	}
}

func TestListShowsUnpublishedToAuthor(t *testing.T) {
	body := do(testStore(), "/posts", "ani").Body.String()
	for _, id := range []string{"pub", "draft", "sched"} {
		if !strings.Contains(body, `"`+id+`"`) {
			t.Fatalf("missing %s in %s", id, body)
		}
	}
}

func TestGetUnpublished(t *testing.T) {
	for _, id := range []string{"draft", "sched"} {
		if c := do(testStore(), "/posts/"+id, "").Code; c != http.StatusNotFound {
			t.Fatalf("%s anon: expected 404, got %d", id, c)
		}
		if c := do(testStore(), "/posts/"+id, "budi").Code; c != http.StatusNotFound {
			t.Fatalf("%s other: expected 404, got %d", id, c)
		}
		if c := do(testStore(), "/posts/"+id, "ani").Code; c != http.StatusOK {
			t.Fatalf("%s author: expected 200, got %d", id, c)
		}
	}
	if c := do(testStore(), "/posts/pub", "").Code; c != http.StatusOK {
		t.Fatalf("published anon: expected 200, got %d", c)
	}
}
