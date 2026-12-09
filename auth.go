package main

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"mime"
	"net"
	"net/http"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	sessionCookie    = "session"
	defaultIter      = 600000
	defaultSessionTT = 24 * time.Hour
	maxLoginBody     = 4 << 10

	maxSessionsPerEmail = 5
	ipLoginLimit        = 30 // percobaan login per IP per menit
	emailLoginLimit     = 5  // percobaan login per email per 15 menit
	maxLimiterKeys      = 10000
)

type manager struct {
	Email        string `json:"email"`
	PasswordHash string `json:"password_hash"`
}

type session struct {
	email   string
	expires time.Time
}

type authService struct {
	mu            sync.Mutex
	managers      map[string]string  // email (lowercase) -> password hash
	sessions      map[string]session // sha256(token) -> session
	ttl           time.Duration
	secureCookies bool
	now           func() time.Time

	dummyIter  int           // iterasi untuk hash tiruan email tak dikenal
	hashSem    chan struct{} // membatasi verifikasi PBKDF2 yang berjalan bersamaan
	ipLimit    *rateLimiter
	emailLimit *rateLimiter
}

// newAuthService menolak hash yang tidak valid atau memakai jumlah iterasi
// berbeda-beda, sebab waktu respons email tak dikenal hanya bisa disamakan
// dengan email terdaftar bila semua hash memakai iterasi yang sama.
func newAuthService(managers []manager, ttl time.Duration, secureCookies bool) (*authService, error) {
	m := make(map[string]string, len(managers))
	dummyIter := defaultIter
	for i, mg := range managers {
		p, ok := parseHash(mg.PasswordHash)
		if !ok {
			return nil, fmt.Errorf("password_hash tidak valid untuk %q", mg.Email)
		}
		if i == 0 {
			dummyIter = p.iter
		} else if p.iter != dummyIter {
			return nil, errors.New("semua password_hash harus memakai jumlah iterasi yang sama")
		}
		m[normalizeEmail(mg.Email)] = mg.PasswordHash
	}
	a := &authService{
		managers:      m,
		sessions:      map[string]session{},
		ttl:           ttl,
		secureCookies: secureCookies,
		now:           time.Now,
		dummyIter:     dummyIter,
		hashSem:       make(chan struct{}, max(1, runtime.NumCPU())),
	}
	clock := func() time.Time { return a.now() }
	a.ipLimit = newRateLimiter(ipLoginLimit, time.Minute, maxLimiterKeys, clock)
	a.emailLimit = newRateLimiter(emailLoginLimit, 15*time.Minute, maxLimiterKeys, clock)
	return a, nil
}

// authFromEnv membangun authService dari environment:
// MANAGERS_FILE (default data/managers.json), SESSION_TTL (durasi Go, default 24h),
// SESSION_COOKIE_SECURE (default true; "false" untuk dev lokal tanpa HTTPS).
func authFromEnv() (*authService, error) {
	path := os.Getenv("MANAGERS_FILE")
	if path == "" {
		path = "data/managers.json"
	}
	var managers []manager
	raw, err := os.ReadFile(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		// tanpa berkas: tidak ada pengelola, semua login ditolak
	case err != nil:
		return nil, err
	default:
		if err := json.Unmarshal(raw, &managers); err != nil {
			return nil, fmt.Errorf("parse %s: %w", path, err)
		}
	}
	ttl := defaultSessionTT
	if v := os.Getenv("SESSION_TTL"); v != "" {
		if ttl, err = time.ParseDuration(v); err != nil || ttl <= 0 {
			return nil, fmt.Errorf("SESSION_TTL tidak valid: %q", v)
		}
	}
	return newAuthService(managers, ttl, os.Getenv("SESSION_COOKIE_SECURE") != "false")
}

func normalizeEmail(e string) string { return strings.ToLower(strings.TrimSpace(e)) }

func registerAuth(mux *http.ServeMux, a *authService) {
	mux.HandleFunc("POST /auth/login", a.login)
	mux.HandleFunc("POST /auth/logout", a.logout)
	mux.HandleFunc("GET /auth/me", a.me)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func tooManyRequests(w http.ResponseWriter, wait time.Duration) {
	w.Header().Set("Retry-After", strconv.Itoa(int(wait.Seconds())+1))
	writeJSON(w, http.StatusTooManyRequests, map[string]string{"error": "terlalu banyak percobaan login"})
}

// clientIP memakai alamat koneksi langsung; header X-Forwarded-For sengaja
// tidak dipercaya karena bisa dipalsukan klien.
func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func (a *authService) login(w http.ResponseWriter, r *http.Request) {
	if ok, wait := a.ipLimit.allow(clientIP(r)); !ok {
		tooManyRequests(w, wait)
		return
	}
	// Hanya JSON: form lintas situs (text/plain, urlencoded) tidak boleh bisa
	// men-set cookie sesi (login CSRF).
	if mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mt != "application/json" {
		writeJSON(w, http.StatusUnsupportedMediaType, map[string]string{"error": "Content-Type harus application/json"})
		return
	}
	var body struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxLoginBody)
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Email == "" || body.Password == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "email dan password wajib diisi"})
		return
	}
	email := normalizeEmail(body.Email)
	// Berlaku untuk semua email (terdaftar atau tidak) agar 429 tidak membocorkan akun.
	if ok, wait := a.emailLimit.allow(email); !ok {
		tooManyRequests(w, wait)
		return
	}
	select {
	case a.hashSem <- struct{}{}:
	default:
		w.Header().Set("Retry-After", "1")
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "server sibuk, coba lagi"})
		return
	}
	ok := a.checkPassword(email, body.Password)
	<-a.hashSem
	if !ok {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "email atau password salah"})
		return
	}
	a.emailLimit.reset(email)
	token, err := a.createSession(email)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "gagal membuat sesi"})
		return
	}
	http.SetCookie(w, a.cookie(token, int(a.ttl.Seconds())))
	writeJSON(w, http.StatusOK, map[string]string{"email": email})
}

func (a *authService) logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(sessionCookie); err == nil {
		a.mu.Lock()
		delete(a.sessions, hashToken(c.Value))
		a.mu.Unlock()
	}
	http.SetCookie(w, a.cookie("", -1))
	w.WriteHeader(http.StatusNoContent)
}

func (a *authService) me(w http.ResponseWriter, r *http.Request) {
	email, ok := a.lookup(r)
	if !ok {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "belum login"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"email": email})
}

func (a *authService) cookie(value string, maxAge int) *http.Cookie {
	return &http.Cookie{
		Name:     sessionCookie,
		Value:    value,
		Path:     "/",
		MaxAge:   maxAge,
		HttpOnly: true,
		Secure:   a.secureCookies,
		SameSite: http.SameSiteLaxMode,
	}
}

// checkPassword selalu menghitung hash agar waktu respons tidak membedakan
// email yang terdaftar dari yang tidak.
func (a *authService) checkPassword(email, password string) bool {
	stored, ok := a.managers[email]
	if !ok {
		_ = pbkdf2SHA256([]byte(password), make([]byte, 16), a.dummyIter, 32)
		return false
	}
	return verifyPassword(stored, password)
}

func (a *authService) createSession(email string) (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	token := base64.RawURLEncoding.EncodeToString(buf)
	now := a.now()
	a.mu.Lock()
	defer a.mu.Unlock()
	// Buang sesi kedaluwarsa; bila email sudah di batas, buang sesinya yang
	// paling lama. Total sesi jadi terbatas (pengelola x maxSessionsPerEmail).
	count, oldestKey := 0, ""
	var oldest time.Time
	for k, s := range a.sessions {
		if !now.Before(s.expires) {
			delete(a.sessions, k)
		} else if s.email == email {
			count++
			if oldestKey == "" || s.expires.Before(oldest) {
				oldestKey, oldest = k, s.expires
			}
		}
	}
	if count >= maxSessionsPerEmail {
		delete(a.sessions, oldestKey)
	}
	a.sessions[hashToken(token)] = session{email: email, expires: now.Add(a.ttl)}
	return token, nil
}

func (a *authService) lookup(r *http.Request) (string, bool) {
	c, err := r.Cookie(sessionCookie)
	if err != nil || c.Value == "" {
		return "", false
	}
	key := hashToken(c.Value)
	a.mu.Lock()
	defer a.mu.Unlock()
	s, ok := a.sessions[key]
	if !ok {
		return "", false
	}
	if !a.now().Before(s.expires) {
		delete(a.sessions, key)
		return "", false
	}
	return s.email, true
}

// hashToken: token sesi tidak disimpan mentah di memori.
func hashToken(t string) string {
	sum := sha256.Sum256([]byte(t))
	return string(sum[:])
}

// hashPassword menghasilkan "pbkdf2-sha256$iter$salt$hash" (base64 std).
func hashPassword(password string, iter int) (string, error) {
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	dk := pbkdf2SHA256([]byte(password), salt, iter, 32)
	return fmt.Sprintf("pbkdf2-sha256$%d$%s$%s", iter,
		base64.StdEncoding.EncodeToString(salt), base64.StdEncoding.EncodeToString(dk)), nil
}

type parsedHash struct {
	iter       int
	salt, want []byte
}

func parseHash(stored string) (parsedHash, bool) {
	parts := strings.Split(stored, "$")
	if len(parts) != 4 || parts[0] != "pbkdf2-sha256" {
		return parsedHash{}, false
	}
	iter, err := strconv.Atoi(parts[1])
	if err != nil || iter <= 0 {
		return parsedHash{}, false
	}
	salt, err1 := base64.StdEncoding.DecodeString(parts[2])
	want, err2 := base64.StdEncoding.DecodeString(parts[3])
	if err1 != nil || err2 != nil || len(want) == 0 {
		return parsedHash{}, false
	}
	return parsedHash{iter, salt, want}, true
}

func verifyPassword(stored, password string) bool {
	p, ok := parseHash(stored)
	if !ok {
		return false
	}
	got := pbkdf2SHA256([]byte(password), p.salt, p.iter, len(p.want))
	return subtle.ConstantTimeCompare(got, p.want) == 1
}

// pbkdf2SHA256 mengimplementasikan PBKDF2 (RFC 8018) dengan HMAC-SHA256;
// crypto/pbkdf2 di stdlib baru ada di Go 1.24, sedangkan go.mod menargetkan 1.22.
func pbkdf2SHA256(password, salt []byte, iter, keyLen int) []byte {
	prf := hmac.New(func() hash.Hash { return sha256.New() }, password)
	hLen := prf.Size()
	blocks := (keyLen + hLen - 1) / hLen
	out := make([]byte, 0, blocks*hLen)
	var idx [4]byte
	for b := 1; b <= blocks; b++ {
		prf.Reset()
		prf.Write(salt)
		binary.BigEndian.PutUint32(idx[:], uint32(b))
		prf.Write(idx[:])
		u := prf.Sum(nil)
		t := append([]byte(nil), u...)
		for i := 1; i < iter; i++ {
			prf.Reset()
			prf.Write(u)
			u = prf.Sum(u[:0])
			for j := range t {
				t[j] ^= u[j]
			}
		}
		out = append(out, t...)
	}
	return out[:keyLen]
}
