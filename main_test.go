package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestHealth(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	rec := httptest.NewRecorder()
	newMux("").ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), `"ok":true`) {
		t.Fatalf("unexpected body: %s", rec.Body.String())
	}
}

func getPosts(t *testing.T, path, query string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/posts"+query, nil)
	rec := httptest.NewRecorder()
	newMux(path).ServeHTTP(rec, req)
	return rec
}

func TestListPosts(t *testing.T) {
	path := filepath.Join(t.TempDir(), "posts.json")
	data := `[{"id":1,"title":"A","status":"draft"},{"id":2,"title":"B","status":"published"}]`
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}

	rec := getPosts(t, path, "")
	var all []Post
	if err := json.Unmarshal(rec.Body.Bytes(), &all); err != nil || rec.Code != 200 || len(all) != 2 {
		t.Fatalf("expected 2 posts, got code=%d body=%s", rec.Code, rec.Body.String())
	}

	rec = getPosts(t, path, "?status=published")
	var pub []Post
	if err := json.Unmarshal(rec.Body.Bytes(), &pub); err != nil || len(pub) != 1 || pub[0].ID != 2 {
		t.Fatalf("unexpected filtered body: %s", rec.Body.String())
	}

	if rec = getPosts(t, path, "?status=bogus"); rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", rec.Code)
	}
}

func TestListPostsMissingFile(t *testing.T) {
	rec := getPosts(t, filepath.Join(t.TempDir(), "none.json"), "")
	if rec.Code != 200 || strings.TrimSpace(rec.Body.String()) != "[]" {
		t.Fatalf("expected empty list, got %d %s", rec.Code, rec.Body.String())
	}
}
