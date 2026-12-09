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
	emailIPLoginLimit   = 5  // percobaan login per pasangan email+IP per 15 menit
	emailLoginLimit     = 20 // percobaan login per email (semua IP) per 15 menit
	maxLimiterKeys      = 10000
	maxEmailLen         = 254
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

	dummyIter    int           // iterasi untuk hash tiruan email tak dikenal
	dummyKeyLen  int           // panjang kunci hash tiruan (sama dengan hash pengelola)
	hashSem      chan struct{} // membatasi verifikasi PBKDF2 yang berjalan bersamaan
	ipLimit      *rateLimiter
	emailIPLimit *rateLimiter
	emailLimit   *rateLimiter
	trustedProxy []*net.IPNet // proxy yang boleh dipercaya untuk X-Forwarded-For
}

// newAuthService menolak hash yang tidak valid atau memakai iterasi/panjang
// berbeda-beda, sebab waktu respons email tak dikenal hanya bisa disamakan
// dengan email terdaftar bila semua hash berbiaya sama.
func newAuthService(managers []manager, ttl time.Duration, secureCookies bool) (*authService, error) {
	m := make(map[string]string, len(managers))
	dummyIter, dummyKeyLen := defaultIter, 32
	for i, mg := range managers {
		p, ok := parseHash(mg.PasswordHash)
		if !ok {
			return nil, fmt.Errorf("password_hash tidak valid untuk %q", mg.Email)
		}
		if i == 0 {
			dummyIter, dummyKeyLen = p.iter, len(p.want)
		} else if p.iter != dummyIter || len(p.want) != dummyKeyLen {
			return nil, errors.New("semua password_hash harus memakai jumlah iterasi dan panjang hash yang sama")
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
		dummyKeyLen:   dummyKeyLen,
		hashSem:       make(chan struct{}, max(1, runtime.NumCPU())),
	}
	clock := func() time.Time { return a.now() }
	const window = 15 * time.Minute
	a.ipLimit = newRateLimiter(ipLoginLimit, time.Minute, maxLimiterKeys, clock)
	a.emailIPLimit = newRateLimiter(emailIPLoginLimit, window, maxLimiterKeys, clock)
	a.emailLimit = newRateLimiter(emailLoginLimit, window, maxLimiterKeys, clock)
	return a, nil
}

// parseTrustedProxies membaca daftar CIDR/IP dipisah koma.
func parseTrustedProxies(v string) ([]*net.IPNet, error) {
	var nets []*net.IPNet
	for _, s := range strings.Split(v, ",") {
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		if !strings.Contains(s, "/") {
			if ip := net.ParseIP(s); ip != nil && ip.To4() != nil {
				s += "/32"
			} else if ip != nil {
				s += "/128"
			}
		}
		_, n, err := net.ParseCIDR(s)
		if err != nil {
			return nil, fmt.Errorf("TRUSTED_PROXIES tidak valid: %q", s)
		}
		nets = append(nets, n)
	}
	return nets, nil
}

// authFromEnv membangun authService dari environment:
// MANAGERS_FILE (default data/managers.json), SESSION_TTL (durasi Go, default 24h),
// SESSION_COOKIE_SECURE (default true; "false" untuk dev lokal tanpa HTTPS),
// TRUSTED_PROXIES (opsional; CIDR/IP reverse proxy dipisah koma).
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
	proxies, err := parseTrustedProxies(os.Getenv("TRUSTED_PROXIES"))
	if err != nil {
		return nil, err
	}
	a, err := newAuthService(managers, ttl, os.Getenv("SESSION_COOKIE_SECURE") != "false")
	if err != nil {
		return nil, err
	}
	a.trustedProxy = proxies
	return a, nil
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

func (a *authService) isTrustedProxy(ip net.IP) bool {
	for _, n := range a.trustedProxy {
		if n.Contains(ip) {
			return true
		}
	}
	return false
}

// clientIP memakai alamat koneksi langsung. X-Forwarded-For hanya dibaca bila
// koneksi datang dari proxy tepercaya (TRUSTED_PROXIES), dan yang dipakai adalah
// entri paling kanan yang bukan proxy tepercaya (entri kiri bisa dipalsukan klien).
// IPv6 dinormalkan ke prefiks /64 agar satu blok tidak bisa melewati batas per IP.
func (a *authService) clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	ip := net.ParseIP(host)
	if ip == nil {
		return host
	}
	if a.isTrustedProxy(ip) {
		hops := strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",")
		for i := len(hops) - 1; i >= 0; i-- {
			hop := net.ParseIP(strings.TrimSpace(hops[i]))
			if hop == nil {
				break // entri tak valid: percayai sampai di sini saja
			}
			ip = hop
			if !a.isTrustedProxy(hop) {
				break
			}
		}
	}
	if ip4 := ip.To4(); ip4 != nil {
		return ip4.String()
	}
	return ip.Mask(net.CIDRMask(64, 128)).String()
}

func (a *authService) login(w http.ResponseWriter, r *http.Request) {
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
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Email == "" || body.Password == "" || len(body.Email) > maxEmailLen {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "email dan password wajib diisi"})
		return
	}
	email := normalizeEmail(body.Email)
	// Slot verifikasi diambil sebelum semua limiter: permintaan murah (415, 400,
	// 503) tidak boleh mengisi limiter, sebab limiter yang penuh oleh key sampah
	// adalah celah penolakan layanan bagi pengguna sah.
	select {
	case a.hashSem <- struct{}{}:
	default:
		w.Header().Set("Retry-After", "1")
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "server sibuk, coba lagi"})
		return
	}
	defer func() { <-a.hashSem }()
	ip := a.clientIP(r)
	if ok, wait := a.ipLimit.allow(ip); !ok {
		tooManyRequests(w, wait)
		return
	}
	// Batas email berlaku untuk semua email (terdaftar atau tidak) agar 429 tidak
	// membocorkan akun. Batas per email+IP lebih ketat; batas per email (semua IP)
	// lebih longgar supaya penyerang dari satu IP tidak mudah mengunci akun
	// pengelola. Hanya key email terdaftar yang dilindungi dari pembuangan saat
	// limiter penuh; key email karangan penyerang boleh dibuang.
	_, registered := a.managers[email]
	allow := func(l *rateLimiter, key string) (bool, time.Duration) {
		if registered {
			return l.allowProtected(key)
		}
		return l.allow(key)
	}
	pairKey := email + "\x00" + ip
	if ok, wait := allow(a.emailIPLimit, pairKey); !ok {
		tooManyRequests(w, wait)
		return
	}
	if ok, wait := allow(a.emailLimit, email); !ok {
		a.emailIPLimit.undo(pairKey) // ditolak murah: jangan habiskan jatah pasangan
		tooManyRequests(w, wait)
		return
	}
	if !a.checkPassword(email, body.Password) {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "email atau password salah"})
		return
	}
	a.emailIPLimit.reset(pairKey)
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
		_ = pbkdf2SHA256([]byte(password), make([]byte, 16), a.dummyIter, a.dummyKeyLen)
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
