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
	a, err := newAuthService([]manager{{Email: "Admin@Example.com", PasswordHash: h}}, time.Hour, true)
	if err != nil {
		t.Fatal(err)
	}
	mux := newMux()
	registerAuth(mux, a)
	return a, mux
}

func doReq(h http.Handler, method, path, body, contentType, remote string, c *http.Cookie) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	if remote != "" {
		req.RemoteAddr = remote
	}
	if c != nil {
		req.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func do(h http.Handler, method, path, body string, c *http.Cookie) *httptest.ResponseRecorder {
	return doReq(h, method, path, body, "application/json", "", c)
}

func login(h http.Handler, email, password string) *httptest.ResponseRecorder {
	return do(h, "POST", "/auth/login", `{"email":"`+email+`","password":"`+password+`"}`, nil)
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
	if a.dummyIter != testIter {
		t.Errorf("dummyIter = %d, want %d", a.dummyIter, testIter)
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

func TestLoginRequiresJSONContentType(t *testing.T) {
	_, h := newTestServer(t)
	body := `{"email":"admin@example.com","password":"rahasia"}`
	for _, ct := range []string{"", "text/plain", "text/plain;charset=UTF-8", "application/x-www-form-urlencoded", "multipart/form-data"} {
		rec := doReq(h, "POST", "/auth/login", body, ct, "", nil)
		if rec.Code != http.StatusUnsupportedMediaType {
			t.Errorf("Content-Type %q: got %d, want 415", ct, rec.Code)
		}
		if len(rec.Result().Cookies()) != 0 {
			t.Errorf("Content-Type %q: cookie tidak boleh di-set", ct)
		}
	}
	if rec := doReq(h, "POST", "/auth/login", body, "application/json; charset=utf-8", "", nil); rec.Code != http.StatusOK {
		t.Errorf("application/json; charset: got %d", rec.Code)
	}
}

func TestLoginEmailRateLimit(t *testing.T) {
	_, h := newTestServer(t)
	for i := 0; i < emailLoginLimit; i++ {
		if rec := login(h, "admin@example.com", "salah"); rec.Code != http.StatusUnauthorized {
			t.Fatalf("percobaan %d: %d", i, rec.Code)
		}
	}
	// Setelah batas, password benar pun ditolak dan tidak ada cookie.
	rec := login(h, "admin@example.com", "rahasia")
	if rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") == "" {
		t.Fatalf("got %d, Retry-After=%q", rec.Code, rec.Header().Get("Retry-After"))
	}
	if len(rec.Result().Cookies()) != 0 {
		t.Error("cookie tidak boleh di-set saat dibatasi")
	}
	// Email tak terdaftar diperlakukan sama (tidak membocorkan akun).
	for i := 0; i < emailLoginLimit; i++ {
		login(h, "nobody@example.com", "x")
	}
	if rec := login(h, "nobody@example.com", "x"); rec.Code != http.StatusTooManyRequests {
		t.Errorf("email tak dikenal: %d", rec.Code)
	}
}

func TestLoginEmailRateLimitWindowAndSuccessReset(t *testing.T) {
	a, h := newTestServer(t)
	now := time.Now()
	a.now = func() time.Time { return now }

	for i := 0; i < emailLoginLimit-1; i++ {
		login(h, "admin@example.com", "salah")
	}
	if rec := login(h, "admin@example.com", "rahasia"); rec.Code != http.StatusOK {
		t.Fatalf("login sah: %d", rec.Code)
	}
	// Sukses mereset penghitung: kita bisa gagal lagi sebanyak batas.
	for i := 0; i < emailLoginLimit; i++ {
		if rec := login(h, "admin@example.com", "salah"); rec.Code != http.StatusUnauthorized {
			t.Fatalf("setelah reset, percobaan %d: %d", i, rec.Code)
		}
	}
	if rec := login(h, "admin@example.com", "salah"); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("harus dibatasi: %d", rec.Code)
	}
	now = now.Add(16 * time.Minute)
	if rec := login(h, "admin@example.com", "rahasia"); rec.Code != http.StatusOK {
		t.Fatalf("setelah jendela berakhir: %d", rec.Code)
	}
}

func TestLoginIPRateLimit(t *testing.T) {
	a, h := newTestServer(t)
	a.ipLimit = newRateLimiter(3, time.Minute, 100, a.now)
	post := func(email, remote string) int {
		return doReq(h, "POST", "/auth/login", `{"email":"`+email+`","password":"x"}`, "application/json", remote, nil).Code
	}
	// Email berbeda-beda tidak menghindari batas per IP.
	for i := 0; i < 3; i++ {
		if c := post(strings.Repeat("a", i+1)+"@example.com", "198.51.100.7:4000"); c != http.StatusUnauthorized {
			t.Fatalf("percobaan %d: %d", i, c)
		}
	}
	if c := post("zzz@example.com", "198.51.100.7:4001"); c != http.StatusTooManyRequests {
		t.Errorf("IP sama, port beda: %d", c)
	}
	if c := post("zzz@example.com", "198.51.100.8:4000"); c != http.StatusUnauthorized {
		t.Errorf("IP lain tidak boleh terkena: %d", c)
	}
}

func TestLoginConcurrencyLimit(t *testing.T) {
	a, h := newTestServer(t)
	a.hashSem = make(chan struct{}, 1)
	a.hashSem <- struct{}{} // slot verifikasi terpakai
	rec := login(h, "admin@example.com", "rahasia")
	if rec.Code != http.StatusServiceUnavailable || rec.Header().Get("Retry-After") == "" {
		t.Fatalf("got %d, Retry-After=%q", rec.Code, rec.Header().Get("Retry-After"))
	}
	<-a.hashSem
	if rec = login(h, "admin@example.com", "rahasia"); rec.Code != http.StatusOK {
		t.Fatalf("setelah slot bebas: %d", rec.Code)
	}
	if len(a.hashSem) != 0 {
		t.Error("slot harus dilepas setelah verifikasi")
	}
}

func TestSessionsPerEmailCapped(t *testing.T) {
	a, h := newTestServer(t)
	now := time.Now()
	a.now = func() time.Time { return now }

	var cookies []*http.Cookie
	for i := 0; i < maxSessionsPerEmail+2; i++ {
		now = now.Add(time.Second)
		cookies = append(cookies, sessionFrom(t, login(h, "admin@example.com", "rahasia")))
	}
	if len(a.sessions) != maxSessionsPerEmail {
		t.Fatalf("jumlah sesi = %d, want %d", len(a.sessions), maxSessionsPerEmail)
	}
	for i, c := range cookies {
		want := http.StatusOK
		if i < 2 { // dua sesi tertua dibuang
			want = http.StatusUnauthorized
		}
		if rec := do(h, "GET", "/auth/me", "", c); rec.Code != want {
			t.Errorf("sesi %d: got %d, want %d", i, rec.Code, want)
		}
	}
}

func TestNewAuthServiceValidatesHashes(t *testing.T) {
	h1, _ := hashPassword("a", testIter)
	h2, _ := hashPassword("a", testIter+1)
	if _, err := newAuthService([]manager{{Email: "x@example.com", PasswordHash: "bukan-hash"}}, time.Hour, true); err == nil {
		t.Error("hash tidak valid harus galat")
	}
	if _, err := newAuthService([]manager{{Email: "x@example.com", PasswordHash: h1}, {Email: "y@example.com", PasswordHash: h2}}, time.Hour, true); err == nil {
		t.Error("iterasi berbeda harus galat")
	}
	a, err := newAuthService(nil, time.Hour, true)
	if err != nil || a.dummyIter != defaultIter {
		t.Errorf("tanpa pengelola: err=%v", err)
	}
}

func TestRateLimiter(t *testing.T) {
	now := time.Now()
	l := newRateLimiter(2, time.Minute, 3, func() time.Time { return now })
	for i := 0; i < 2; i++ {
		if ok, _ := l.allow("k"); !ok {
			t.Fatalf("percobaan %d ditolak", i)
		}
	}
	if ok, wait := l.allow("k"); ok || wait <= 0 || wait > time.Minute {
		t.Errorf("ok=%v wait=%v", ok, wait)
	}
	l.reset("k")
	if ok, _ := l.allow("k"); !ok {
		t.Error("setelah reset harus lolos")
	}
	// Jumlah key dibatasi.
	for i := 0; i < 10; i++ {
		l.allow(string(rune('a' + i)))
		if len(l.hits) > 3 {
			t.Fatalf("key = %d, melebihi batas", len(l.hits))
		}
	}
	now = now.Add(2 * time.Minute)
	if ok, _ := l.allow("k"); !ok {
		t.Error("setelah jendela berakhir harus lolos")
	}
}
