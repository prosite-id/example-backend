package main

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"html"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
)

const (
	maxBodyBytes   = 4 << 10
	maxFieldLen    = 256
	maxFailures    = 5
	lockDuration   = 15 * time.Minute
	sessionTTL     = 8 * time.Hour
	sessionCookie  = "sesi"
	csrfCookie     = "csrf"
	loginPath      = "/masuk"
	afterLoginPath = "/admin"
)

const (
	maxUserAttempts = 20
	maxLimiterKeys  = 10000
)

// attempt mencatat percobaan login dalam satu jendela waktu lockDuration.
type attempt struct {
	count int
	start time.Time
}

type server struct {
	mu       sync.Mutex
	sessions map[string]time.Time
	attempts map[string]*attempt
	now      func() time.Time
}

func newMux() *http.ServeMux {
	s := &server{
		sessions: map[string]time.Time{},
		attempts: map[string]*attempt{},
		now:      time.Now,
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]bool{"ok": true})
	})
	mux.HandleFunc("GET "+loginPath, s.showLogin)
	mux.HandleFunc("POST "+loginPath, s.handleLogin)
	mux.HandleFunc("GET "+afterLoginPath, s.handleAdmin)
	return mux
}

const loginPage = `<!doctype html>
<html lang="id">
<head><meta charset="utf-8"><title>Masuk Pengelola</title></head>
<body>
<h1>Masuk Pengelola</h1>
{{ERROR}}
<form method="post" action="/masuk">
<input type="hidden" name="csrf" value="{{CSRF}}">
<label>Nama pengguna <input type="text" name="username" maxlength="256" required></label>
<label>Kata sandi <input type="password" name="password" maxlength="256" required></label>
<button type="submit">Masuk</button>
</form>
</body>
</html>`

func randomToken() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}

func setCookie(w http.ResponseWriter, name, value string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name:     name,
		Value:    value,
		Path:     "/",
		MaxAge:   maxAge,
		HttpOnly: true,
		Secure:   true,
		SameSite: http.SameSiteStrictMode,
	})
}

func renderLogin(w http.ResponseWriter, status int, errMsg string) {
	token := randomToken()
	setCookie(w, csrfCookie, token, int(lockDuration.Seconds()))
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Content-Security-Policy", "frame-ancestors 'none'")
	h.Set("X-Frame-Options", "DENY")
	h.Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	msg := ""
	if errMsg != "" {
		msg = `<p role="alert">` + html.EscapeString(errMsg) + `</p>`
	}
	page := strings.Replace(loginPage, "{{ERROR}}", msg, 1)
	page = strings.Replace(page, "{{CSRF}}", token, 1)
	_, _ = io.WriteString(w, page)
}

func (s *server) showLogin(w http.ResponseWriter, r *http.Request) {
	renderLogin(w, http.StatusOK, "")
}

// clientIP memakai RemoteAddr: asumsi server diakses langsung. Di belakang reverse proxy
// semua klien berbagi satu IP, jadi perlu penanganan header proxy tepercaya; batas per
// nama pengguna (maxUserAttempts) tetap berlaku untuk tebakan dari banyak IP.
func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// reserve mencatat satu percobaan untuk tiap kunci secara atomik (di bawah satu mutex)
// dan menolak bila salah satu kunci sudah melewati batasnya dalam jendela lockDuration.
// Percobaan dihitung sebelum kredensial diperiksa, jadi permintaan paralel tidak bisa lolos.
func (s *server) reserve(ipKey, userKey string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	if len(s.attempts) >= maxLimiterKeys {
		for k, a := range s.attempts {
			if now.Sub(a.start) >= lockDuration {
				delete(s.attempts, k)
			}
		}
	}
	keys := []struct {
		key   string
		limit int
	}{{ipKey, maxFailures}, {userKey, maxUserAttempts}}
	cur := make([]*attempt, len(keys))
	for i, k := range keys {
		a := s.attempts[k.key]
		if a != nil && now.Sub(a.start) >= lockDuration {
			delete(s.attempts, k.key)
			a = nil
		}
		if a == nil {
			if len(s.attempts) >= maxLimiterKeys {
				return false // tabel penuh: tolak (fail closed)
			}
			a = &attempt{start: now}
		}
		if a.count >= k.limit {
			return false
		}
		cur[i] = a
	}
	for i, k := range keys {
		cur[i].count++
		s.attempts[k.key] = cur[i]
	}
	return true
}

// release menghapus hitungan setelah login berhasil.
func (s *server) release(ipKey, userKey string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.attempts, ipKey)
	delete(s.attempts, userKey)
}

func hashEqual(a, b string) bool {
	ha := sha256.Sum256([]byte(a))
	hb := sha256.Sum256([]byte(b))
	return subtle.ConstantTimeCompare(ha[:], hb[:]) == 1
}

// handleLogin memeriksa kredensial pengelola dari env ADMIN_USERNAME dan ADMIN_PASSWORD.
func (s *server) handleLogin(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	if err := r.ParseForm(); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			http.Error(w, "permintaan terlalu besar", http.StatusRequestEntityTooLarge)
			return
		}
		http.Error(w, "permintaan tidak valid", http.StatusBadRequest)
		return
	}
	user := r.PostForm.Get("username")
	pass := r.PostForm.Get("password")
	if len(user) > maxFieldLen || len(pass) > maxFieldLen {
		http.Error(w, "permintaan tidak valid", http.StatusBadRequest)
		return
	}

	c, err := r.Cookie(csrfCookie)
	if err != nil || c.Value == "" || !hashEqual(c.Value, r.PostForm.Get("csrf")) {
		renderLogin(w, http.StatusForbidden, "Sesi formulir tidak valid. Muat ulang halaman.")
		return
	}

	ipKey, userKey := "ip:"+clientIP(r), "user:"+user
	if !s.reserve(ipKey, userKey) {
		w.Header().Set("Retry-After", "900")
		renderLogin(w, http.StatusTooManyRequests, "Terlalu banyak percobaan. Coba lagi nanti.")
		return
	}

	wantUser := os.Getenv("ADMIN_USERNAME")
	wantPass := os.Getenv("ADMIN_PASSWORD")
	userOK := hashEqual(user, wantUser)
	passOK := hashEqual(pass, wantPass)
	if wantUser == "" || wantPass == "" || !userOK || !passOK {
		renderLogin(w, http.StatusUnauthorized, "Nama pengguna atau kata sandi salah.")
		return
	}

	s.release(ipKey, userKey)
	token := randomToken()
	s.mu.Lock()
	s.sessions[token] = s.now().Add(sessionTTL)
	s.mu.Unlock()
	setCookie(w, sessionCookie, token, int(sessionTTL.Seconds()))
	setCookie(w, csrfCookie, "", -1)
	http.Redirect(w, r, afterLoginPath, http.StatusSeeOther)
}

func (s *server) validSession(r *http.Request) bool {
	c, err := r.Cookie(sessionCookie)
	if err != nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	exp, ok := s.sessions[c.Value]
	if ok && !s.now().Before(exp) {
		delete(s.sessions, c.Value)
		return false
	}
	return ok
}

func (s *server) handleAdmin(w http.ResponseWriter, r *http.Request) {
	if !s.validSession(r) {
		http.Redirect(w, r, loginPath, http.StatusSeeOther)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = io.WriteString(w, `<!doctype html><html lang="id"><head><meta charset="utf-8"><title>Pengelola</title></head><body><h1>Selamat datang, pengelola</h1></body></html>`)
}

func main() {
	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}
	srv := &http.Server{
		Addr:              ":" + port,
		Handler:           newMux(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	log.Printf("listening on :%s", port)
	log.Fatal(srv.ListenAndServe())
}
