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

func TestTulisanBatasPanjang(t *testing.T) {
	mux := newTestMux(t, t.TempDir())
	judul := `{"judul":"` + strings.Repeat("a", MaxJudul+1) + `"}`
	isi := `{"judul":"a","isi":"` + strings.Repeat("b", MaxIsi+1) + `"}`
	for name, body := range map[string]string{"judul": judul, "isi": isi} {
		if rec := doJSON(mux, http.MethodPost, "/tulisan", body); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: expected 400, got %d", name, rec.Code)
		}
	}
}

func TestTulisanBatasJumlah(t *testing.T) {
	store, err := NewTulisanStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	// Isi langsung agar tidak menulis ke disk MaxTulisan kali.
	store.data.Tulisan = make([]Tulisan, MaxTulisan)
	for i := range store.data.Tulisan {
		store.data.Tulisan[i].ID = i + 1
	}
	rec := doJSON(newMux(store), http.MethodPost, "/tulisan", `{"judul":"a"}`)
	if rec.Code != http.StatusInsufficientStorage {
		t.Fatalf("expected 507, got %d", rec.Code)
	}
}

func TestTulisanPaginasi(t *testing.T) {
	mux := newTestMux(t, t.TempDir())
	for i := 0; i < 5; i++ {
		doJSON(mux, http.MethodPost, "/tulisan", `{"judul":"t"}`)
	}
	rec := doJSON(mux, http.MethodGet, "/tulisan?limit=2&offset=3", "")
	var list []Tulisan
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 || list[0].ID != 4 || rec.Header().Get("X-Total-Count") != "5" {
		t.Fatalf("unexpected page: %+v total=%s", list, rec.Header().Get("X-Total-Count"))
	}
	rec = doJSON(mux, http.MethodGet, "/tulisan?offset=99", "")
	if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != "[]" {
		t.Fatalf("offset di luar jangkauan: %d %s", rec.Code, rec.Body.String())
	}
	for _, q := range []string{"limit=0", "limit=101", "limit=x", "offset=-1"} {
		if rec := doJSON(mux, http.MethodGet, "/tulisan?"+q, ""); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: expected 400, got %d", q, rec.Code)
		}
	}
}

func TestTulisanBodyKetat(t *testing.T) {
	mux := newTestMux(t, t.TempDir())
	besar := `{"judul":"a","isi":"` + strings.Repeat("b", maxBody) + `"}`
	if rec := doJSON(mux, http.MethodPost, "/tulisan", besar); rec.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("body besar: expected 413, got %d", rec.Code)
	}
	for name, body := range map[string]string{
		"field asing": `{"judul":"a","x":1}`,
		"data sisa":   `{"judul":"a"} {"judul":"b"}`,
	} {
		if rec := doJSON(mux, http.MethodPost, "/tulisan", body); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: expected 400, got %d", name, rec.Code)
		}
	}
}

func TestTulisanFilterOrganisasi(t *testing.T) {
	store, err := NewTulisanStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Create("org-a", "a", "", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Get("org-b", 1); err != ErrTidakDitemukan {
		t.Fatalf("expected ErrTidakDitemukan, got %v", err)
	}
	if list, total := store.List("org-b", 0, 10); len(list) != 0 || total != 0 {
		t.Fatalf("org-b melihat data org-a: %+v", list)
	}
}

func TestTulisanMuatValidasi(t *testing.T) {
	tulis := func(isi string) string {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, tulisanFileName), []byte(isi), 0o644); err != nil {
			t.Fatal(err)
		}
		return dir
	}
	if _, err := NewTulisanStore(tulis(`{"versi":2,"next_id":1,"tulisan":[]}`)); err == nil {
		t.Error("versi tak dikenal seharusnya ditolak")
	}
	if _, err := NewTulisanStore(tulis(`{"versi":1,"next_id":1,"tulisan":[{"id":1},{"id":1}]}`)); err == nil {
		t.Error("id ganda seharusnya ditolak")
	}
	s, err := NewTulisanStore(tulis(`{"versi":1,"next_id":1,"tulisan":[{"id":7,"judul":"x"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Create("", "baru", "", ""); got.ID != 8 {
		t.Fatalf("next_id harus mengikuti id terbesar, got %d", got.ID)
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
