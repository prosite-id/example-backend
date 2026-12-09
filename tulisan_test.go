package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func newTestMux(t *testing.T, dir string) *http.ServeMux {
	t.Helper()
	store, err := NewTulisanStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	return newMux(store)
}

func doJSON(mux *http.ServeMux, method, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

func TestTulisanCreateAndGet(t *testing.T) {
	mux := newTestMux(t, t.TempDir())

	rec := doJSON(mux, http.MethodPost, "/tulisan", `{"judul":"  Halo  ","isi":"dunia"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", rec.Code, rec.Body.String())
	}
	var created Tulisan
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	if created.ID != 1 || created.Judul != "Halo" || created.Status != StatusDraf {
		t.Fatalf("unexpected tulisan: %+v", created)
	}

	rec = doJSON(mux, http.MethodGet, "/tulisan/1", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}

	rec = doJSON(mux, http.MethodGet, "/tulisan", "")
	var list []Tulisan
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 {
		t.Fatalf("expected 1 tulisan, got %d", len(list))
	}
}

func TestTulisanListKosong(t *testing.T) {
	rec := doJSON(newTestMux(t, t.TempDir()), http.MethodGet, "/tulisan", "")
	if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != "[]" {
		t.Fatalf("unexpected response: %d %s", rec.Code, rec.Body.String())
	}
}

func TestTulisanValidasi(t *testing.T) {
	mux := newTestMux(t, t.TempDir())
	cases := map[string]string{
		"judul kosong":   `{"judul":"   "}`,
		"status invalid": `{"judul":"a","status":"x"}`,
		"json rusak":     `{`,
	}
	for name, body := range cases {
		if rec := doJSON(mux, http.MethodPost, "/tulisan", body); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: expected 400, got %d", name, rec.Code)
		}
	}
}

func TestTulisanGetTidakAda(t *testing.T) {
	mux := newTestMux(t, t.TempDir())
	if rec := doJSON(mux, http.MethodGet, "/tulisan/99", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", rec.Code)
	}
	if rec := doJSON(mux, http.MethodGet, "/tulisan/abc", ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", rec.Code)
	}
}

func TestTulisanPersisten(t *testing.T) {
	dir := t.TempDir()
	mux := newTestMux(t, dir)
	doJSON(mux, http.MethodPost, "/tulisan", `{"judul":"satu","status":"terbit"}`)

	mux = newTestMux(t, dir)
	rec := doJSON(mux, http.MethodPost, "/tulisan", `{"judul":"dua"}`)
	var second Tulisan
	if err := json.Unmarshal(rec.Body.Bytes(), &second); err != nil {
		t.Fatal(err)
	}
	if second.ID != 2 {
		t.Fatalf("expected id 2 after reload, got %d", second.ID)
	}
	rec = doJSON(mux, http.MethodGet, "/tulisan/1", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"terbit"`) {
		t.Fatalf("tulisan 1 not persisted: %d %s", rec.Code, rec.Body.String())
	}
}
