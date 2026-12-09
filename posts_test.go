package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func do(mux http.Handler, method, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

func TestWritePage(t *testing.T) {
	rec := do(newMux(), http.MethodGet, "/write", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "post-form") {
		t.Fatalf("unexpected: %d %s", rec.Code, rec.Body.String())
	}
}

func TestCreateAndUpdatePost(t *testing.T) {
	mux := newMux()
	rec := do(mux, http.MethodPost, "/posts", `{"title":"Halo","body":"Isi"}`)
	if rec.Code != http.StatusCreated || !strings.Contains(rec.Body.String(), `"id":1`) {
		t.Fatalf("create: %d %s", rec.Code, rec.Body.String())
	}
	rec = do(mux, http.MethodPut, "/posts/1", `{"title":"Baru","body":"Isi baru"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("update: %d %s", rec.Code, rec.Body.String())
	}
	rec = do(mux, http.MethodGet, "/posts/1", "")
	if !strings.Contains(rec.Body.String(), `"title":"Baru"`) {
		t.Fatalf("get: %s", rec.Body.String())
	}
}

func TestPostValidationAndNotFound(t *testing.T) {
	mux := newMux()
	if rec := do(mux, http.MethodPost, "/posts", `{"title":" ","body":"x"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", rec.Code)
	}
	if rec := do(mux, http.MethodPost, "/posts", `not json`); rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", rec.Code)
	}
	if rec := do(mux, http.MethodPut, "/posts/99", `{"title":"a","body":"b"}`); rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", rec.Code)
	}
	if rec := do(mux, http.MethodGet, "/posts/abc", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", rec.Code)
	}
}
