package main

import (
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const testIter = 1000

func TestPBKDF2Vectors(t *testing.T) {
	cases := []struct {
		iter int
		want string
	}{
		{1, "120fb6cffcf8b32c43e7225256c4f837a86548c92ccc35480805987cb70be17b"},
		{2, "ae4d0c95af6b46d32d0adff928f06dd02a303f8ef3c251dfd6e2d85a95474c43"},
		{4096, "c5e478d59288c841aa530db6845c4c8d962893a001ce4e11a4963873aa98134a"},
	}
	for _, c := range cases {
		got := hex.EncodeToString(pbkdf2SHA256([]byte("password"), []byte("salt"), c.iter, 32))
		if got != c.want {
			t.Errorf("iter %d: got %s, want %s", c.iter, got, c.want)
		}
	}
}

func TestVerifyPassword(t *testing.T) {
	h, err := hashPassword("rahasia", testIter)
	if err != nil {
		t.Fatal(err)
	}
	if !verifyPassword(h, "rahasia") {
		t.Error("password benar ditolak")
	}
	if verifyPassword(h, "salah") {
		t.Error("password salah diterima")
	}
	for _, bad := range []string{"", "plain", "pbkdf2-sha256$x$a$b", "md5$1$YQ==$YQ=="} {
		if verifyPassword(bad, "rahasia") {
			t.Errorf("hash tidak valid %q diterima", bad)
		}
	}
}

func newTestServer(t *testing.T) (*authService, http.Handler) {
	t.Helper()
	h, err := hashPassword("rahasia", testIter)
	if err != nil {
		t.Fatal(err)
	}
	a := newAuthService([]manager{{Email: "Admin@Example.com", PasswordHash: h}}, time.Hour, true)
	mux := newMux()
	registerAuth(mux, a)
	return a, mux
}

func do(h http.Handler, method, path, body string, c *http.Cookie) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if c != nil {
		req.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func sessionFrom(t *testing.T, rec *httptest.ResponseRecorder) *http.Cookie {
	t.Helper()
	for _, c := range rec.Result().Cookies() {
		if c.Name == sessionCookie {
			return c
		}
	}
	t.Fatal("cookie sesi tidak ada")
	return nil
}

func TestLoginMeLogoutFlow(t *testing.T) {
	_, h := newTestServer(t)

	rec := do(h, "POST", "/auth/login", `{"email":" admin@example.com ","password":"rahasia"}`, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("login: %d %s", rec.Code, rec.Body.String())
	}
	c := sessionFrom(t, rec)
	if !c.HttpOnly || !c.Secure || c.SameSite != http.SameSiteLaxMode || c.Value == "" {
		t.Errorf("atribut cookie tidak aman: %+v", c)
	}

	rec = do(h, "GET", "/auth/me", "", c)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"email":"admin@example.com"`) {
		t.Fatalf("me: %d %s", rec.Code, rec.Body.String())
	}

	rec = do(h, "POST", "/auth/logout", "", c)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("logout: %d", rec.Code)
	}
	if cleared := sessionFrom(t, rec); cleared.MaxAge >= 0 {
		t.Errorf("cookie tidak dihapus: %+v", cleared)
	}

	if rec = do(h, "GET", "/auth/me", "", c); rec.Code != http.StatusUnauthorized {
		t.Fatalf("me setelah logout: %d", rec.Code)
	}
}

func TestLoginRejects(t *testing.T) {
	_, h := newTestServer(t)
	cases := []struct {
		name, body string
		want       int
	}{
		{"password salah", `{"email":"admin@example.com","password":"x"}`, http.StatusUnauthorized},
		{"email tak dikenal", `{"email":"nobody@example.com","password":"rahasia"}`, http.StatusUnauthorized},
		{"body kosong", ``, http.StatusBadRequest},
		{"json rusak", `{`, http.StatusBadRequest},
		{"field kosong", `{"email":"admin@example.com"}`, http.StatusBadRequest},
		{"body terlalu besar", `{"email":"a","password":"` + strings.Repeat("x", maxLoginBody) + `"}`, http.StatusBadRequest},
	}
	for _, c := range cases {
		rec := do(h, "POST", "/auth/login", c.body, nil)
		if rec.Code != c.want {
			t.Errorf("%s: got %d, want %d", c.name, rec.Code, c.want)
		}
		if len(rec.Result().Cookies()) != 0 {
			t.Errorf("%s: cookie tidak boleh di-set", c.name)
		}
	}
}

func TestMeWithoutOrInvalidSession(t *testing.T) {
	_, h := newTestServer(t)
	if rec := do(h, "GET", "/auth/me", "", nil); rec.Code != http.StatusUnauthorized {
		t.Errorf("tanpa cookie: %d", rec.Code)
	}
	bogus := &http.Cookie{Name: sessionCookie, Value: "bogus"}
	if rec := do(h, "GET", "/auth/me", "", bogus); rec.Code != http.StatusUnauthorized {
		t.Errorf("cookie palsu: %d", rec.Code)
	}
}

func TestSessionExpires(t *testing.T) {
	a, h := newTestServer(t)
	now := time.Now()
	a.now = func() time.Time { return now }

	c := sessionFrom(t, do(h, "POST", "/auth/login", `{"email":"admin@example.com","password":"rahasia"}`, nil))
	if rec := do(h, "GET", "/auth/me", "", c); rec.Code != http.StatusOK {
		t.Fatalf("sebelum kedaluwarsa: %d", rec.Code)
	}
	now = now.Add(time.Hour)
	if rec := do(h, "GET", "/auth/me", "", c); rec.Code != http.StatusUnauthorized {
		t.Fatalf("setelah kedaluwarsa: %d", rec.Code)
	}
	if len(a.sessions) != 0 {
		t.Errorf("sesi kedaluwarsa tidak dibersihkan")
	}
}

func TestAuthMethodsAndHealth(t *testing.T) {
	_, h := newTestServer(t)
	if rec := do(h, "GET", "/auth/login", "", nil); rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("GET /auth/login: %d", rec.Code)
	}
	if rec := do(h, "GET", "/health", "", nil); rec.Code != http.StatusOK {
		t.Errorf("health: %d", rec.Code)
	}
}

func TestAuthFromEnv(t *testing.T) {
	dir := t.TempDir()
	hash, err := hashPassword("pw", testIter)
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "managers.json")
	if err := os.WriteFile(file, []byte(`[{"email":"m@example.com","password_hash":"`+hash+`"}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MANAGERS_FILE", file)
	t.Setenv("SESSION_TTL", "30m")
	t.Setenv("SESSION_COOKIE_SECURE", "false")
	a, err := authFromEnv()
	if err != nil {
		t.Fatal(err)
	}
	if a.ttl != 30*time.Minute || a.secureCookies || !a.checkPassword("m@example.com", "pw") {
		t.Errorf("konfigurasi env tidak terbaca: %+v", a)
	}

	t.Setenv("MANAGERS_FILE", filepath.Join(dir, "tidak-ada.json"))
	if a, err = authFromEnv(); err != nil || len(a.managers) != 0 {
		t.Errorf("berkas hilang harus berarti tanpa pengelola: %v", err)
	}

	t.Setenv("SESSION_TTL", "abc")
	if _, err = authFromEnv(); err == nil {
		t.Error("SESSION_TTL tidak valid harus galat")
	}
}
