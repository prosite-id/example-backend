package main

import (
	"sync"
	"time"
)

type hitWindow struct {
	count int
	start time.Time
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

// allow mencatat satu percobaan; bila melewati batas mengembalikan false
// beserta sisa waktu sampai jendela berakhir.
func (l *rateLimiter) allow(key string) (bool, time.Duration) {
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
			// Penuh oleh key yang sudah di batas: tolak key baru (fail closed)
			// daripada membuang hitungan yang sedang memblokir.
			return false, l.window
		}
		w = &hitWindow{start: now}
		l.hits[key] = w
	}
	if w.count >= l.limit {
		return false, w.start.Add(l.window).Sub(now)
	}
	w.count++
	return true, 0
}

func (l *rateLimiter) reset(key string) {
	l.mu.Lock()
	delete(l.hits, key)
	l.mu.Unlock()
}

// makeRoom membuang entri kedaluwarsa; bila masih penuh, membuang satu entri
// yang BELUM mencapai batas (hitungan terkecil, lalu yang tertua). Entri yang
// sudah di batas tidak pernah dibuang. Mengembalikan false bila tidak ada ruang.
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
		if w.count >= l.limit {
			continue
		}
		if v == nil || w.count < v.count || (w.count == v.count && w.start.Before(v.start)) {
			victim, v = k, w
		}
	}
	if v == nil {
		return false
	}
	delete(l.hits, victim)
	return true
}
