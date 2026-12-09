package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
)

// doAs sends a request as user "u1" in the given org ("" = no identity headers).
func doAs(t *testing.T, mux http.Handler, org, method, path, body string) (*httptest.ResponseRecorder, Post) {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if org != "" {
		req.Header.Set(headerUserID, "u1")
		req.Header.Set(headerOrgID, org)
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	var p Post
	_ = json.Unmarshal(rec.Body.Bytes(), &p)
	return rec, p
}

func TestPostLifecycle(t *testing.T) {
	mux := newMux()

	rec, p := doAs(t, mux, "a", "POST", "/posts", `{"title":"Halo","body":"isi"}`)
	if rec.Code != http.StatusCreated || p.ID != 1 || p.Status != "draft" || p.OrgID != "a" || p.OwnerID != "u1" {
		t.Fatalf("create: %d %+v", rec.Code, p)
	}

	rec, p = doAs(t, mux, "a", "PUT", "/posts/1", `{"title":"Halo2","body":"baru"}`)
	if rec.Code != http.StatusOK || p.Title != "Halo2" || p.Status != "draft" {
		t.Fatalf("update: %d %+v", rec.Code, p)
	}

	rec, p = doAs(t, mux, "a", "GET", "/posts/1", "")
	if rec.Code != http.StatusOK || p.Title != "Halo2" || p.Body != "baru" {
		t.Fatalf("get: %d %+v", rec.Code, p)
	}

	rec, p = doAs(t, mux, "a", "POST", "/posts/1/publish", "")
	if rec.Code != http.StatusOK || p.Status != "published" || p.PublishedAt == nil {
		t.Fatalf("publish: %d %+v", rec.Code, p)
	}
	if rec, _ = doAs(t, mux, "a", "POST", "/posts/1/publish", ""); rec.Code != http.StatusConflict {
		t.Fatalf("republish expected 409, got %d", rec.Code)
	}
	if rec, _ = doAs(t, mux, "a", "PUT", "/posts/1", `{"title":"x"}`); rec.Code != http.StatusConflict {
		t.Fatalf("update published expected 409, got %d", rec.Code)
	}

	rec, _ = doAs(t, mux, "a", "GET", "/posts?status=draft", "")
	if strings.TrimSpace(rec.Body.String()) != "[]" {
		t.Fatalf("expected no drafts, got %s", rec.Body.String())
	}
	rec, _ = doAs(t, mux, "a", "GET", "/posts?status=published", "")
	if !strings.Contains(rec.Body.String(), `"Halo2"`) {
		t.Fatalf("expected published post, got %s", rec.Body.String())
	}
}

func TestOrgIsolation(t *testing.T) {
	mux := newMux()
	doAs(t, mux, "a", "POST", "/posts", `{"title":"rahasia"}`)

	for _, c := range [][2]string{
		{"GET", "/posts/1"},
		{"PUT", "/posts/1"},
		{"POST", "/posts/1/publish"},
	} {
		if rec, _ := doAs(t, mux, "b", c[0], c[1], `{"title":"x"}`); rec.Code != http.StatusNotFound {
			t.Errorf("%s %s as other org: expected 404, got %d", c[0], c[1], rec.Code)
		}
	}
	rec, _ := doAs(t, mux, "b", "GET", "/posts", "")
	if strings.TrimSpace(rec.Body.String()) != "[]" {
		t.Fatalf("other org sees posts: %s", rec.Body.String())
	}
	for _, m := range [][2]string{{"GET", "/posts"}, {"GET", "/posts/1"}, {"POST", "/posts"}, {"PUT", "/posts/1"}, {"POST", "/posts/1/publish"}} {
		if rec, _ := doAs(t, mux, "", m[0], m[1], `{"title":"x"}`); rec.Code != http.StatusUnauthorized {
			t.Errorf("%s %s without identity: expected 401, got %d", m[0], m[1], rec.Code)
		}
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
		{"POST", "/posts", `{"title":"x","extra":1}`, 400},
		{"POST", "/posts", `{"title":"x"}{"title":"y"}`, 400},
		{"POST", "/posts", `{"title":"` + strings.Repeat("a", maxTitleRunes+1) + `"}`, 400},
		{"POST", "/posts", `{"title":"x","body":"` + strings.Repeat("a", maxBodyBytes+1) + `"}`, 400},
		{"POST", "/posts", `{"title":"x","body":"` + strings.Repeat("a", maxRequestBytes) + `"}`, 413},
		{"GET", "/posts/99", "", 404},
		{"GET", "/posts/abc", "", 400},
		{"GET", "/posts?status=bogus", "", 400},
		{"GET", "/posts?limit=0", "", 400},
		{"GET", "/posts?offset=-1", "", 400},
		{"PUT", "/posts/99", `{"title":"x"}`, 404},
		{"POST", "/posts/99/publish", "", 404},
	}
	for _, c := range cases {
		if rec, _ := doAs(t, mux, "a", c.method, c.path, c.body); rec.Code != c.code {
			t.Errorf("%s %s: expected %d, got %d", c.method, c.path, c.code, rec.Code)
		}
	}
}

func TestPaginationAndQuota(t *testing.T) {
	mux := newMux()
	for i := 0; i < maxPostsPerOrg; i++ {
		if rec, _ := doAs(t, mux, "a", "POST", "/posts", `{"title":"t`+strconv.Itoa(i)+`"}`); rec.Code != http.StatusCreated {
			t.Fatalf("create %d: %d", i, rec.Code)
		}
	}
	if rec, _ := doAs(t, mux, "a", "POST", "/posts", `{"title":"lebih"}`); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429, got %d", rec.Code)
	}
	if rec, _ := doAs(t, mux, "b", "POST", "/posts", `{"title":"ok"}`); rec.Code != http.StatusCreated {
		t.Fatalf("other org should not be limited, got %d", rec.Code)
	}

	rec, _ := doAs(t, mux, "a", "GET", "/posts", "")
	var list []Post
	_ = json.Unmarshal(rec.Body.Bytes(), &list)
	if len(list) != defaultLimit {
		t.Fatalf("expected default limit %d, got %d", defaultLimit, len(list))
	}
	rec, _ = doAs(t, mux, "a", "GET", "/posts?limit=2&offset=3", "")
	list = nil
	_ = json.Unmarshal(rec.Body.Bytes(), &list)
	if len(list) != 2 || list[0].Title != "t3" {
		t.Fatalf("unexpected page: %+v", list)
	}
}
