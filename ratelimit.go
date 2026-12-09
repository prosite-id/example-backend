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
// Jumlah key dibatasi `maxKeys` agar memori tidak tumbuh tanpa batas; bila penuh,
// entri kedaluwarsa dibuang lebih dulu, lalu satu entri sembarang.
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
		if len(l.hits) >= l.maxKeys {
			l.evict(now)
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

func (l *rateLimiter) evict(now time.Time) {
	for k, w := range l.hits {
		if !now.Before(w.start.Add(l.window)) {
			delete(l.hits, k)
		}
	}
	if len(l.hits) >= l.maxKeys {
		for k := range l.hits {
			delete(l.hits, k)
			break
		}
	}
}
