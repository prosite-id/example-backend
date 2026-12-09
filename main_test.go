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

var testTokens = map[string]string{"tok-a": "orgA", "tok-b": "orgB"}

func TestHealth(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	rec := httptest.NewRecorder()
	newMux("", nil).ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), `"ok":true`) {
		t.Fatalf("unexpected body: %s", rec.Body.String())
	}
}

func writePosts(t *testing.T, data string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "posts.json")
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func getPosts(t *testing.T, path, query, token string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/posts"+query, nil)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	newMux(path, testTokens).ServeHTTP(rec, req)
	return rec
}

func decode(t *testing.T, rec *httptest.ResponseRecorder) []Post {
	t.Helper()
	var out []Post
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || rec.Code != 200 {
		t.Fatalf("code=%d body=%s", rec.Code, rec.Body.String())
	}
	return out
}

const sample = `[
{"id":1,"org_id":"orgA","title":"A1","status":"draft"},
{"id":2,"org_id":"orgA","title":"A2","status":"published"},
{"id":3,"org_id":"orgB","title":"B1","status":"archived"},
{"id":4,"org_id":"orgA","title":"A3","status":"published"}]`

func TestListPostsFilterAndOrgScope(t *testing.T) {
	path := writePosts(t, sample)

	if got := decode(t, getPosts(t, path, "", "tok-a")); len(got) != 3 {
		t.Fatalf("orgA expected 3 posts, got %d", len(got))
	}
	got := decode(t, getPosts(t, path, "?status=published", "tok-a"))
	if len(got) != 2 {
		t.Fatalf("expected 2 published, got %d", len(got))
	}
	// akses lintas organisasi: orgB tidak boleh melihat tulisan orgA
	got = decode(t, getPosts(t, path, "", "tok-b"))
	if len(got) != 1 || got[0].ID != 3 {
		t.Fatalf("orgB must see only its own post, got %+v", got)
	}
	if got = decode(t, getPosts(t, path, "?status=draft", "tok-b")); len(got) != 0 {
		t.Fatalf("orgB must not see orgA drafts, got %+v", got)
	}
	if rec := getPosts(t, path, "?status=bogus", "tok-a"); rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", rec.Code)
	}
}

func TestListPostsAuth(t *testing.T) {
	path := writePosts(t, sample)
	for _, tok := range []string{"", "wrong"} {
		rec := getPosts(t, path, "", tok)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("token %q: expected 401, got %d", tok, rec.Code)
		}
		if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
			t.Fatalf("error content type = %q", ct)
		}
	}
	// tanpa token terkonfigurasi, semua akses ditolak
	req := httptest.NewRequest(http.MethodGet, "/posts", nil)
	req.Header.Set("Authorization", "Bearer ")
	rec := httptest.NewRecorder()
	newMux(path, nil).ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", rec.Code)
	}
}

func TestListPostsPagination(t *testing.T) {
	path := writePosts(t, sample)
	got := decode(t, getPosts(t, path, "?limit=1&offset=1", "tok-a"))
	if len(got) != 1 || got[0].ID != 2 {
		t.Fatalf("unexpected page: %+v", got)
	}
	for _, q := range []string{"?limit=0", "?limit=101", "?limit=x", "?offset=-1"} {
		if rec := getPosts(t, path, q, "tok-a"); rec.Code != http.StatusBadRequest {
			t.Fatalf("%s: expected 400, got %d", q, rec.Code)
		}
	}
}

func TestListPostsMissingFile(t *testing.T) {
	rec := getPosts(t, filepath.Join(t.TempDir(), "none.json"), "", "tok-a")
	if rec.Code != 200 || strings.TrimSpace(rec.Body.String()) != "[]" {
		t.Fatalf("expected empty list, got %d %s", rec.Code, rec.Body.String())
	}
}

func TestListPostsCorruptFile(t *testing.T) {
	rec := getPosts(t, writePosts(t, `{not json`), "", "tok-a")
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500, got %d", rec.Code)
	}
	if body := rec.Body.String(); !strings.Contains(body, "failed to load posts") || strings.Contains(body, "invalid character") {
		t.Fatalf("expected generic message, got %s", body)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Fatalf("content type = %q", ct)
	}
}

func TestParseTokens(t *testing.T) {
	got := parseTokens(" a=orgA, b=orgB ,bad,=x,y=")
	if len(got) != 2 || got["a"] != "orgA" || got["b"] != "orgB" {
		t.Fatalf("unexpected tokens: %v", got)
	}
}
