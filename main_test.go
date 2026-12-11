package main

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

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

var csrfRe = regexp.MustCompile(`name="csrf" value="([0-9a-f]+)"`)

func cookieByName(rec *httptest.ResponseRecorder, name string) *http.Cookie {
	for _, c := range rec.Result().Cookies() {
		if c.Name == name {
			return c
		}
	}
	return nil
}

// postLogin mengambil token CSRF lewat GET lalu mengirim form; mutate bisa mengubah isi form.
func postLogin(t *testing.T, mux http.Handler, user, pass string, mutate func(*url.Values)) *httptest.ResponseRecorder {
	t.Helper()
	get := httptest.NewRecorder()
	mux.ServeHTTP(get, httptest.NewRequest(http.MethodGet, "/masuk", nil))
	m := csrfRe.FindStringSubmatch(get.Body.String())
	if m == nil {
		t.Fatalf("csrf token not found in form")
	}
	form := url.Values{"username": {user}, "password": {pass}, "csrf": {m[1]}}
	if mutate != nil {
		mutate(&form)
	}
	req := httptest.NewRequest(http.MethodPost, "/masuk", strings.NewReader(form.Encode()))
	req.RemoteAddr = "192.0.2.1:1234"
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(cookieByName(get, csrfCookie))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

func TestLoginPage(t *testing.T) {
	rec := httptest.NewRecorder()
	newMux().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/masuk", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `type="password"`) {
		t.Fatalf("unexpected response: %d %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Header().Get("Content-Security-Policy"), "frame-ancestors 'none'") ||
		rec.Header().Get("X-Frame-Options") != "DENY" {
		t.Fatalf("missing anti-framing headers")
	}
	if cookieByName(rec, csrfCookie) == nil {
		t.Fatalf("missing csrf cookie")
	}
}

func TestLoginSuccessCreatesSession(t *testing.T) {
	t.Setenv("ADMIN_USERNAME", "admin")
	t.Setenv("ADMIN_PASSWORD", "rahasia")
	mux := newMux()
	rec := postLogin(t, mux, "admin", "rahasia", nil)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/admin" {
		t.Fatalf("expected 303 to /admin, got %d %q", rec.Code, rec.Header().Get("Location"))
	}
	sess := cookieByName(rec, sessionCookie)
	if sess == nil || !sess.HttpOnly || !sess.Secure || sess.SameSite != http.SameSiteStrictMode || len(sess.Value) < 32 {
		t.Fatalf("bad session cookie: %+v", sess)
	}

	req := httptest.NewRequest(http.MethodGet, "/admin", nil)
	req.AddCookie(sess)
	adm := httptest.NewRecorder()
	mux.ServeHTTP(adm, req)
	if adm.Code != http.StatusOK {
		t.Fatalf("expected 200 on /admin with session, got %d", adm.Code)
	}

	anon := httptest.NewRecorder()
	mux.ServeHTTP(anon, httptest.NewRequest(http.MethodGet, "/admin", nil))
	if anon.Code != http.StatusSeeOther || anon.Header().Get("Location") != "/masuk" {
		t.Fatalf("expected redirect to /masuk, got %d", anon.Code)
	}
}

func TestLoginWrongPassword(t *testing.T) {
	t.Setenv("ADMIN_USERNAME", "admin")
	t.Setenv("ADMIN_PASSWORD", "rahasia")
	rec := postLogin(t, newMux(), "admin", "salah", nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", rec.Code)
	}
	if cookieByName(rec, sessionCookie) != nil {
		t.Fatalf("session must not be issued")
	}
}

func TestLoginUnconfigured(t *testing.T) {
	t.Setenv("ADMIN_USERNAME", "")
	t.Setenv("ADMIN_PASSWORD", "")
	if rec := postLogin(t, newMux(), "", "", nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", rec.Code)
	}
}

func TestLoginCSRFRejected(t *testing.T) {
	t.Setenv("ADMIN_USERNAME", "admin")
	t.Setenv("ADMIN_PASSWORD", "rahasia")
	rec := postLogin(t, newMux(), "admin", "rahasia", func(f *url.Values) {
		f.Set("csrf", "palsu")
	})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403, got %d", rec.Code)
	}
}

func TestLoginIgnoresQueryString(t *testing.T) {
	t.Setenv("ADMIN_USERNAME", "admin")
	t.Setenv("ADMIN_PASSWORD", "rahasia")
	mux := newMux()
	get := httptest.NewRecorder()
	mux.ServeHTTP(get, httptest.NewRequest(http.MethodGet, "/masuk", nil))
	tok := csrfRe.FindStringSubmatch(get.Body.String())[1]
	req := httptest.NewRequest(http.MethodPost, "/masuk?username=admin&password=rahasia", strings.NewReader("csrf="+tok))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(cookieByName(get, csrfCookie))
	out := httptest.NewRecorder()
	mux.ServeHTTP(out, req)
	if out.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", out.Code)
	}
}

func TestLoginBodyLimits(t *testing.T) {
	t.Setenv("ADMIN_USERNAME", "admin")
	t.Setenv("ADMIN_PASSWORD", "rahasia")
	big := strings.Repeat("a", maxBodyBytes+1)
	if rec := postLogin(t, newMux(), "admin", big, nil); rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("expected 413, got %d", rec.Code)
	}
	long := strings.Repeat("a", maxFieldLen+1)
	if rec := postLogin(t, newMux(), long, "x", nil); rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", rec.Code)
	}
}

func TestReserveAtomicUnderConcurrency(t *testing.T) {
	s := &server{attempts: map[string]*attempt{}, now: time.Now}
	var granted atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 200; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			if s.reserve("ip:x", "user:u"+strconv.Itoa(i)) {
				granted.Add(1)
			}
		}(i)
	}
	wg.Wait()
	if granted.Load() != maxFailures {
		t.Fatalf("expected %d reservations, got %d", maxFailures, granted.Load())
	}
}

func TestReserveWindowExpiresAndBounded(t *testing.T) {
	now := time.Now()
	s := &server{attempts: map[string]*attempt{}, now: func() time.Time { return now }}
	for i := 0; i < maxFailures; i++ {
		s.reserve("ip:x", "user:a")
	}
	if s.reserve("ip:x", "user:a") {
		t.Fatalf("expected lock")
	}
	now = now.Add(lockDuration)
	if !s.reserve("ip:x", "user:a") {
		t.Fatalf("expected window to expire")
	}
	now = now.Add(lockDuration)
	for i := 0; i < maxLimiterKeys*2; i++ {
		s.reserve("ip:"+strconv.Itoa(i), "user:b")
	}
	if len(s.attempts) > maxLimiterKeys {
		t.Fatalf("limiter map unbounded: %d", len(s.attempts))
	}
}

func TestLoginRateLimit(t *testing.T) {
	t.Setenv("ADMIN_USERNAME", "admin")
	t.Setenv("ADMIN_PASSWORD", "rahasia")
	mux := newMux()
	for i := 0; i < maxFailures; i++ {
		if rec := postLogin(t, mux, "admin", "salah", nil); rec.Code != http.StatusUnauthorized {
			t.Fatalf("attempt %d: expected 401, got %d", i, rec.Code)
		}
	}
	// Setelah terkunci, bahkan kredensial benar ditolak dengan 429.
	if rec := postLogin(t, mux, "admin", "rahasia", nil); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429, got %d", rec.Code)
	}
}
