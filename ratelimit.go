package main

import (
	"sync"
	"time"
)

type hitWindow struct {
	count     int
	start     time.Time
	protected bool
}

// rateLimiter membatasi `limit` percobaan per key dalam jendela tetap `window`.
// Jumlah key dibatasi `maxKeys` agar memori tidak tumbuh tanpa batas (lihat makeRoom).
type rateLimiter struct {
	mu      sync.Mutex
	limit   int
	window  time.Duration
	maxKeys int
	now     func() time.Time
	hits    map[string]*hitWindow
}

func newRateLimiter(limit int, window time.Duration, maxKeys int, now func() time.Time) *rateLimiter {
	return &rateLimiter{limit: limit, window: window, maxKeys: maxKeys, now: now, hits: map[string]*hitWindow{}}
}

// allow mencatat satu percobaan untuk key yang boleh dibuang saat limiter penuh;
// bila melewati batas mengembalikan false beserta sisa waktu sampai jendela berakhir.
func (l *rateLimiter) allow(key string) (bool, time.Duration) { return l.hit(key, false) }

// allowProtected sama dengan allow, tetapi key-nya tidak dibuang saat sudah
// mencapai batas. Dipakai untuk key yang jumlahnya terbatas dan tidak bisa
// dibuat sembarangan oleh penyerang (email pengelola terdaftar).
func (l *rateLimiter) allowProtected(key string) (bool, time.Duration) { return l.hit(key, true) }

func (l *rateLimiter) hit(key string, protected bool) (bool, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	w, ok := l.hits[key]
	if ok && !now.Before(w.start.Add(l.window)) {
		delete(l.hits, key)
		ok = false
	}
	if !ok {
		if len(l.hits) >= l.maxKeys && !l.makeRoom(now) {
			return false, l.window
		}
		w = &hitWindow{start: now, protected: protected}
		l.hits[key] = w
	}
	if w.count >= l.limit {
		return false, w.start.Add(l.window).Sub(now)
	}
	w.count++
	return true, 0
}

// undo membatalkan satu percobaan yang sudah dicatat (mis. permintaan yang
// akhirnya ditolak oleh limiter lain), agar tidak menghabiskan jatah key ini.
func (l *rateLimiter) undo(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if w, ok := l.hits[key]; ok {
		if w.count--; w.count <= 0 {
			delete(l.hits, key)
		}
	}
}

func (l *rateLimiter) reset(key string) {
	l.mu.Lock()
	delete(l.hits, key)
	l.mu.Unlock()
}

// makeRoom membuang entri kedaluwarsa; bila masih penuh, membuang satu korban
// dengan urutan prioritas: entri tak terlindungi sebelum yang terlindungi, yang
// belum di batas sebelum yang sudah di batas, lalu hitungan terkecil, lalu yang
// tertua. Entri terlindungi yang sudah di batas (pengelola sah yang sedang
// diblokir) tidak pernah dibuang; hanya bila semuanya begitu, makeRoom false.
// Dengan begitu limiter tidak pernah mengunci key baru hanya karena penuh oleh
// key sampah, dan penyerang tidak bisa menyingkirkan blokir email target.
func (l *rateLimiter) makeRoom(now time.Time) bool {
	for k, w := range l.hits {
		if !now.Before(w.start.Add(l.window)) {
			delete(l.hits, k)
		}
	}
	if len(l.hits) < l.maxKeys {
		return true
	}
	victim := ""
	var v *hitWindow
	for k, w := range l.hits {
		if v == nil || l.evictBefore(w, v) {
			victim, v = k, w
		}
	}
	if v == nil || (v.protected && v.count >= l.limit) {
		return false
	}
	delete(l.hits, victim)
	return true
}

func (l *rateLimiter) evictBefore(a, b *hitWindow) bool {
	if a.protected != b.protected {
		return !a.protected
	}
	if ab, bb := a.count >= l.limit, b.count >= l.limit; ab != bb {
		return !ab
	}
	if a.count != b.count {
		return a.count < b.count
	}
	return a.start.Before(b.start)
}
