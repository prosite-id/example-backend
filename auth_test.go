package main

import (
	"encoding/base64"
	"encoding/hex"
	"fmt"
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
	if a.dummyIter != testIter || a.dummyKeyLen != 32 {
		t.Errorf("dummyIter = %d, dummyKeyLen = %d", a.dummyIter, a.dummyKeyLen)
	}
	if len(a.trustedProxy) != 0 {
		t.Error("tanpa TRUSTED_PROXIES tidak boleh ada proxy tepercaya")
	}
	t.Setenv("TRUSTED_PROXIES", "10.0.0.0/8, 192.0.2.1,2001:db8::1")
	if a, err = authFromEnv(); err != nil || len(a.trustedProxy) != 3 {
		t.Errorf("TRUSTED_PROXIES: err=%v", err)
	}
	t.Setenv("TRUSTED_PROXIES", "bukan-ip")
	if _, err = authFromEnv(); err == nil {
		t.Error("TRUSTED_PROXIES tidak valid harus galat")
	}
	t.Setenv("TRUSTED_PROXIES", "")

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
	for i := 0; i < emailIPLoginLimit; i++ {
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
	for i := 0; i < emailIPLoginLimit; i++ {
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

	for i := 0; i < emailIPLoginLimit-1; i++ {
		login(h, "admin@example.com", "salah")
	}
	if rec := login(h, "admin@example.com", "rahasia"); rec.Code != http.StatusOK {
		t.Fatalf("login sah: %d", rec.Code)
	}
	// Sukses mereset penghitung: kita bisa gagal lagi sebanyak batas.
	for i := 0; i < emailIPLoginLimit; i++ {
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
	// Panjang hash berbeda (64 byte = 2 blok PBKDF2) juga ditolak.
	h64 := fmt.Sprintf("pbkdf2-sha256$%d$%s$%s", testIter,
		base64.StdEncoding.EncodeToString(make([]byte, 16)),
		base64.StdEncoding.EncodeToString(pbkdf2SHA256([]byte("a"), make([]byte, 16), testIter, 64)))
	if _, err := newAuthService([]manager{{Email: "x@example.com", PasswordHash: h1}, {Email: "y@example.com", PasswordHash: h64}}, time.Hour, true); err == nil {
		t.Error("panjang hash berbeda harus galat")
	}
	a, err := newAuthService([]manager{{Email: "y@example.com", PasswordHash: h64}}, time.Hour, true)
	if err != nil || a.dummyKeyLen != 64 {
		t.Errorf("panjang hash tunggal: err=%v", err)
	}
	a, err = newAuthService(nil, time.Hour, true)
	if err != nil || a.dummyIter != defaultIter || a.dummyKeyLen != 32 {
		t.Errorf("tanpa pengelola: err=%v", err)
	}
}

func TestLoginEmailLimitAcrossIPs(t *testing.T) {
	_, h := newTestServer(t)
	post := func(remote string) int {
		return doReq(h, "POST", "/auth/login", `{"email":"admin@example.com","password":"x"}`, "application/json", remote, nil).Code
	}
	// Penyerang dari banyak IP: tiap IP dibatasi 5, total per email dibatasi 20.
	n := 0
	for ip := 1; ip <= emailLoginLimit/emailIPLoginLimit; ip++ {
		for i := 0; i < emailIPLoginLimit; i++ {
			if c := post(fmt.Sprintf("198.51.100.%d:1", ip)); c != http.StatusUnauthorized {
				t.Fatalf("percobaan %d: %d", n, c)
			}
			n++
		}
	}
	if c := post("198.51.100.200:1"); c != http.StatusTooManyRequests {
		t.Errorf("IP baru setelah batas per email: %d", c)
	}
}

func TestLoginPairLimitDoesNotLockOtherIPs(t *testing.T) {
	_, h := newTestServer(t)
	post := func(remote, pw string) int {
		return doReq(h, "POST", "/auth/login", `{"email":"admin@example.com","password":"`+pw+`"}`, "application/json", remote, nil).Code
	}
	for i := 0; i < emailIPLoginLimit; i++ {
		post("203.0.113.5:1", "salah")
	}
	if c := post("203.0.113.5:1", "rahasia"); c != http.StatusTooManyRequests {
		t.Fatalf("IP penyerang: %d", c)
	}
	// Pengelola sah dari IP lain tetap bisa masuk.
	if c := post("192.0.2.77:1", "rahasia"); c != http.StatusOK {
		t.Errorf("IP lain: %d", c)
	}
}

func TestLoginRejectsOverlongEmail(t *testing.T) {
	_, h := newTestServer(t)
	rec := login(h, strings.Repeat("a", maxEmailLen)+"@example.com", "x")
	if rec.Code != http.StatusBadRequest {
		t.Errorf("got %d", rec.Code)
	}
}

func TestSaturatedConcurrencyDoesNotFillEmailLimiters(t *testing.T) {
	a, h := newTestServer(t)
	a.hashSem = make(chan struct{}, 1)
	a.hashSem <- struct{}{}
	for i := 0; i < 5; i++ {
		if rec := login(h, fmt.Sprintf("spam%d@example.com", i), "x"); rec.Code != http.StatusServiceUnavailable {
			t.Fatalf("got %d", rec.Code)
		}
	}
	if len(a.emailLimit.hits) != 0 || len(a.emailIPLimit.hits) != 0 {
		t.Errorf("limiter email terisi oleh permintaan 503: %d/%d", len(a.emailLimit.hits), len(a.emailIPLimit.hits))
	}
}

func TestClientIP(t *testing.T) {
	a, _ := newTestServer(t)
	nets, err := parseTrustedProxies("10.0.0.0/8")
	if err != nil {
		t.Fatal(err)
	}
	a.trustedProxy = nets
	ip := func(remote string, xff ...string) string {
		req := httptest.NewRequest("GET", "/", nil)
		req.RemoteAddr = remote
		for _, v := range xff {
			req.Header.Add("X-Forwarded-For", v)
		}
		return a.clientIP(req)
	}
	cases := []struct{ name, got, want string }{
		{"langsung", ip("198.51.100.1:1"), "198.51.100.1"},
		{"XFF dari klien biasa diabaikan", ip("198.51.100.1:1", "1.2.3.4"), "198.51.100.1"},
		{"proxy tepercaya", ip("10.0.0.5:1", "203.0.113.9"), "203.0.113.9"},
		{"entri kiri dipalsukan", ip("10.0.0.5:1", "1.2.3.4, 203.0.113.9, 10.0.0.7"), "203.0.113.9"},
		{"proxy tanpa XFF", ip("10.0.0.5:1"), "10.0.0.5"},
		{"XFF tak valid", ip("10.0.0.5:1", "sampah"), "10.0.0.5"},
		{"IPv6 /64", ip("[2001:db8:1:2:aaaa:bbbb:cccc:dddd]:1"), "2001:db8:1:2::"},
		{"IPv6 via proxy", ip("10.0.0.5:1", "2001:db8:1:2::9"), "2001:db8:1:2::"},
	}
	for _, c := range cases {
		if c.got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, c.got, c.want)
		}
	}
}

func TestLoginIPv6SameBlockSharesLimit(t *testing.T) {
	a, h := newTestServer(t)
	a.ipLimit = newRateLimiter(2, time.Minute, 100, a.now)
	post := func(remote string) int {
		return doReq(h, "POST", "/auth/login", `{"email":"admin@example.com","password":"x"}`, "application/json", remote, nil).Code
	}
	post("[2001:db8:1:2::1]:1")
	post("[2001:db8:1:2:ffff::5]:1")
	if c := post("[2001:db8:1:2::9]:1"); c != http.StatusTooManyRequests {
		t.Errorf("blok /64 sama: %d", c)
	}
	if c := post("[2001:db8:1:3::9]:1"); c != http.StatusUnauthorized {
		t.Errorf("blok /64 lain: %d", c)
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

func TestRateLimiterNeverEvictsBlockedKeys(t *testing.T) {
	now := time.Now()
	l := newRateLimiter(2, time.Hour, 3, func() time.Time { return now })
	l.allowProtected("target")
	l.allowProtected("target") // mencapai batas
	if ok, _ := l.allowProtected("target"); ok {
		t.Fatal("target harus terblokir")
	}
	// Banjir key baru (tak terlindungi) tidak boleh menyingkirkan target.
	for i := 0; i < 50; i++ {
		l.allow(fmt.Sprintf("spam%d", i))
		if ok, _ := l.allowProtected("target"); ok {
			t.Fatalf("target ter-reset setelah %d key sampah", i+1)
		}
	}
	if len(l.hits) > 3 {
		t.Errorf("key = %d, melebihi batas", len(l.hits))
	}
}

func TestRateLimiterRejectsNewKeysWhenAllProtectedAndBlocked(t *testing.T) {
	now := time.Now()
	l := newRateLimiter(1, time.Hour, 2, func() time.Time { return now })
	l.allowProtected("a")
	l.allowProtected("b") // keduanya terlindungi dan sudah di batas
	if ok, _ := l.allow("c"); ok {
		t.Error("key baru harus ditolak saat semua entri terlindungi dan terblokir")
	}
	if _, ok := l.hits["a"]; !ok {
		t.Error("entri terlindungi yang terblokir tidak boleh dibuang")
	}
	now = now.Add(2 * time.Hour)
	if ok, _ := l.allow("c"); !ok {
		t.Error("setelah jendela berakhir key baru harus diterima")
	}
}

func TestRateLimiterUnprotectedBlockedKeysAreEvictable(t *testing.T) {
	now := time.Now()
	l := newRateLimiter(1, time.Hour, 3, func() time.Time { return now })
	for i := 0; i < 3; i++ {
		l.allow(fmt.Sprintf("k%d", i)) // semua di batas
		now = now.Add(time.Second)
	}
	// Penuh oleh key terblokir yang tak terlindungi: key baru tetap diterima
	// (yang tertua dibuang), limiter tidak mengunci pendatang baru.
	if ok, _ := l.allow("baru"); !ok {
		t.Fatal("key baru ditolak padahal entri lama boleh dibuang")
	}
	if _, ok := l.hits["k0"]; ok {
		t.Error("entri tertua seharusnya dibuang")
	}
	if len(l.hits) != 3 {
		t.Errorf("key = %d, want 3", len(l.hits))
	}
}

func TestRateLimiterEvictionPrefersUnprotected(t *testing.T) {
	now := time.Now()
	l := newRateLimiter(5, time.Hour, 2, func() time.Time { return now })
	l.allowProtected("admin")
	l.allow("x")
	l.allow("y") // harus membuang x, bukan admin
	if _, ok := l.hits["admin"]; !ok {
		t.Error("key terlindungi dibuang lebih dulu")
	}
	if _, ok := l.hits["x"]; ok {
		t.Error("key tak terlindungi seharusnya dibuang")
	}
}

func TestRateLimiterUndo(t *testing.T) {
	now := time.Now()
	l := newRateLimiter(2, time.Hour, 10, func() time.Time { return now })
	l.allow("k")
	l.allow("k")
	l.undo("k")
	if ok, _ := l.allow("k"); !ok {
		t.Error("setelah undo harus ada jatah satu percobaan")
	}
	l.undo("k")
	l.undo("k")
	if _, ok := l.hits["k"]; ok {
		t.Error("entri berhitungan 0 harus dihapus")
	}
	l.undo("tidak-ada") // tidak boleh panik
}

func TestCheapRequestsDoNotFillIPLimiter(t *testing.T) {
	a, h := newTestServer(t)
	for i := 0; i < 50; i++ {
		remote := fmt.Sprintf("[2001:db8:%x::1]:1", i)
		doReq(h, "POST", "/auth/login", `{"email":"a@example.com","password":"x"}`, "text/plain", remote, nil) // 415
		doReq(h, "POST", "/auth/login", `{`, "application/json", remote, nil)                                  // 400
		doReq(h, "POST", "/auth/login", `{"email":"","password":""}`, "application/json", remote, nil)         // 400
	}
	if n := len(a.ipLimit.hits); n != 0 {
		t.Errorf("permintaan 415/400 mengisi ipLimit: %d key", n)
	}
}

func TestFullIPLimiterDoesNotLockOutNewIPs(t *testing.T) {
	a, h := newTestServer(t)
	a.ipLimit = newRateLimiter(1, time.Minute, 3, a.now)
	post := func(remote string) int {
		return doReq(h, "POST", "/auth/login", `{"email":"admin@example.com","password":"x"}`, "application/json", remote, nil).Code
	}
	// Penuhi limiter dengan IP yang semuanya sudah di batas.
	for i := 1; i <= 3; i++ {
		if c := post(fmt.Sprintf("198.51.100.%d:1", i)); c != http.StatusUnauthorized {
			t.Fatalf("IP %d: %d", i, c)
		}
	}
	// IP sah yang belum tercatat tetap dilayani.
	if c := post("203.0.113.50:1"); c != http.StatusUnauthorized {
		t.Errorf("IP baru saat limiter penuh: %d, want 401", c)
	}
	if len(a.ipLimit.hits) > 3 {
		t.Errorf("key = %d, melebihi batas", len(a.ipLimit.hits))
	}
}

func TestUnknownEmailFloodDoesNotLockRegisteredManager(t *testing.T) {
	a, h := newTestServer(t)
	a.ipLimit = newRateLimiter(1000, time.Minute, 100, a.now)
	a.emailIPLimit = newRateLimiter(emailIPLoginLimit, 15*time.Minute, 4, a.now)
	a.emailLimit = newRateLimiter(emailLoginLimit, 15*time.Minute, 4, a.now)
	post := func(email, remote, pw string) int {
		return doReq(h, "POST", "/auth/login", `{"email":"`+email+`","password":"`+pw+`"}`, "application/json", remote, nil).Code
	}
	// Banjir email karangan, masing-masing sampai terblokir, dari banyak IP.
	for i := 0; i < 30; i++ {
		for j := 0; j < emailIPLoginLimit; j++ {
			post(fmt.Sprintf("palsu%d@example.com", i), fmt.Sprintf("198.51.100.%d:1", i+1), "x")
		}
	}
	// Pengelola sah dari IP baru tetap bisa masuk.
	if c := post("admin@example.com", "203.0.113.9:1", "rahasia"); c != http.StatusOK {
		t.Fatalf("pengelola sah terkunci oleh banjir email palsu: %d", c)
	}
}

func TestFloodDoesNotResetRegisteredManagerBlock(t *testing.T) {
	a, h := newTestServer(t)
	a.ipLimit = newRateLimiter(1000, time.Minute, 100, a.now)
	a.emailIPLimit = newRateLimiter(emailIPLoginLimit, 15*time.Minute, 4, a.now)
	a.emailLimit = newRateLimiter(emailLoginLimit, 15*time.Minute, 4, a.now)
	post := func(email, remote, pw string) int {
		return doReq(h, "POST", "/auth/login", `{"email":"`+email+`","password":"`+pw+`"}`, "application/json", remote, nil).Code
	}
	for i := 0; i < emailIPLoginLimit; i++ {
		post("admin@example.com", "203.0.113.9:1", "salah")
	}
	if c := post("admin@example.com", "203.0.113.9:1", "rahasia"); c != http.StatusTooManyRequests {
		t.Fatalf("harus terblokir: %d", c)
	}
	for i := 0; i < 200; i++ {
		post(fmt.Sprintf("palsu%d@example.com", i), fmt.Sprintf("198.51.100.%d:1", i%250+1), "x")
	}
	if c := post("admin@example.com", "203.0.113.9:1", "rahasia"); c != http.StatusTooManyRequests {
		t.Errorf("blokir email target ter-reset oleh banjir key: %d", c)
	}
}

func TestGlobalEmailDenyDoesNotConsumePairQuota(t *testing.T) {
	a, h := newTestServer(t)
	a.emailLimit = newRateLimiter(2, 15*time.Minute, 100, a.now)
	for i := 0; i < 2; i++ {
		if rec := login(h, "admin@example.com", "salah"); rec.Code != http.StatusUnauthorized {
			t.Fatalf("percobaan %d: %d", i, rec.Code)
		}
	}
	for i := 0; i < 5; i++ {
		if rec := login(h, "admin@example.com", "salah"); rec.Code != http.StatusTooManyRequests {
			t.Fatalf("harus ditolak batas email: %d", rec.Code)
		}
	}
	w := a.emailIPLimit.hits["admin@example.com\x00192.0.2.1"]
	if w == nil || w.count != 2 {
		t.Errorf("penolakan murah menambah hitungan pasangan: %+v", w)
	}
}
