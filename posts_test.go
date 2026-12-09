package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func do(t *testing.T, mux http.Handler, method, path, body string) (*httptest.ResponseRecorder, Post) {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	var p Post
	_ = json.Unmarshal(rec.Body.Bytes(), &p)
	return rec, p
}

func TestPostLifecycle(t *testing.T) {
	mux := newMux()

	rec, p := do(t, mux, "POST", "/posts", `{"title":"Halo","body":"isi"}`)
	if rec.Code != http.StatusCreated || p.ID != 1 || p.Status != "draft" {
		t.Fatalf("create: %d %+v", rec.Code, p)
	}

	rec, p = do(t, mux, "PUT", "/posts/1", `{"title":"Halo2","body":"baru"}`)
	if rec.Code != http.StatusOK || p.Title != "Halo2" || p.Status != "draft" {
		t.Fatalf("update: %d %+v", rec.Code, p)
	}

	rec, p = do(t, mux, "POST", "/posts/1/publish", "")
	if rec.Code != http.StatusOK || p.Status != "published" || p.PublishedAt == nil {
		t.Fatalf("publish: %d %+v", rec.Code, p)
	}

	if rec, _ = do(t, mux, "POST", "/posts/1/publish", ""); rec.Code != http.StatusConflict {
		t.Fatalf("republish expected 409, got %d", rec.Code)
	}

	rec, _ = do(t, mux, "GET", "/posts?status=draft", "")
	if strings.TrimSpace(rec.Body.String()) != "[]" {
		t.Fatalf("expected no drafts, got %s", rec.Body.String())
	}
	rec, _ = do(t, mux, "GET", "/posts?status=published", "")
	if !strings.Contains(rec.Body.String(), `"Halo2"`) {
		t.Fatalf("expected published post, got %s", rec.Body.String())
	}
}

func TestPostErrors(t *testing.T) {
	mux := newMux()
	cases := []struct {
		method, path, body string
		code               int
	}{
		{"POST", "/posts", `{"title":" "}`, 400},
		{"POST", "/posts", `nope`, 400},
		{"GET", "/posts/99", "", 404},
		{"GET", "/posts/abc", "", 400},
		{"PUT", "/posts/99", `{"title":"x"}`, 404},
		{"POST", "/posts/99/publish", "", 404},
	}
	for _, c := range cases {
		if rec, _ := do(t, mux, c.method, c.path, c.body); rec.Code != c.code {
			t.Errorf("%s %s: expected %d, got %d", c.method, c.path, c.code, rec.Code)
		}
	}
}
