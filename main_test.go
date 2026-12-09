package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSitePages(t *testing.T) {
	for _, p := range pages {
		req := httptest.NewRequest(http.MethodGet, p.Path, nil)
		rec := httptest.NewRecorder()
		newMux().ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: expected 200, got %d", p.Path, rec.Code)
		}
		body := rec.Body.String()
		for _, want := range []string{`name="viewport"`, `<nav`, `href="/tentang"`, "<h1>" + p.Title + "</h1>"} {
			if !strings.Contains(body, want) {
				t.Fatalf("%s: missing %q", p.Path, want)
			}
		}
	}
}

func TestUnknownPageNotFound(t *testing.T) {
	rec := httptest.NewRecorder()
	newMux().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/tidak-ada", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", rec.Code)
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
