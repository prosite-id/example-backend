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

func TestPostsPublishedNewestFirst(t *testing.T) {
	path := filepath.Join(t.TempDir(), "posts.json")
	data := `[
	{"id":"1","title":"old","status":"published","published_at":"2026-01-01T00:00:00Z"},
	{"id":"2","title":"draft","status":"draft","published_at":"2026-03-01T00:00:00Z"},
	{"id":"3","title":"new","status":"published","published_at":"2026-02-01T00:00:00Z"}]`
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	newMuxWithPosts(path).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/posts", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	var got []Post
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].ID != "3" || got[1].ID != "1" {
		t.Fatalf("unexpected posts: %+v", got)
	}
}

func TestPostsMissingFileIsEmptyList(t *testing.T) {
	rec := httptest.NewRecorder()
	newMuxWithPosts(filepath.Join(t.TempDir(), "none.json")).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/posts", nil))
	if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != "[]" {
		t.Fatalf("unexpected: %d %s", rec.Code, rec.Body.String())
	}
}

func TestHealth(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	rec := httptest.NewRecorder()
	newMux().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), `"ok":true`) {
		t.Fatalf("unexpected body: %s", rec.Body.String())
	}
}
