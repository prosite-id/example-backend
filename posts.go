package main

import (
	"encoding/json"
	"net/http"
	"time"
)

// Post adalah tulisan. PublishedAt nil berarti draf; waktu di masa depan
// berarti terjadwal. Keduanya dianggap belum tayang.
type Post struct {
	ID          string     `json:"id"`
	Title       string     `json:"title"`
	Author      string     `json:"author"`
	PublishedAt *time.Time `json:"published_at,omitempty"`
}

// IsPublished melaporkan apakah tulisan sudah tayang pada waktu now.
func (p Post) IsPublished(now time.Time) bool {
	return p.PublishedAt != nil && !p.PublishedAt.After(now)
}

// VisibleTo: tulisan tayang terlihat oleh semua orang; tulisan belum tayang
// hanya oleh penulisnya. viewer kosong berarti pengunjung anonim.
func (p Post) VisibleTo(viewer string, now time.Time) bool {
	if p.IsPublished(now) {
		return true
	}
	return viewer != "" && viewer == p.Author
}

type postStore struct {
	posts []Post
	now   func() time.Time
}

// viewer diambil dari header X-User; autentikasi sebenarnya di luar lingkup
// tugas ini dan harus menggantikan header ini.
func viewerOf(r *http.Request) string { return r.Header.Get("X-User") }

func (s *postStore) register(mux *http.ServeMux) {
	mux.HandleFunc("GET /posts", func(w http.ResponseWriter, r *http.Request) {
		out := []Post{}
		for _, p := range s.posts {
			if p.VisibleTo(viewerOf(r), s.now()) {
				out = append(out, p)
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(out)
	})
	mux.HandleFunc("GET /posts/{id}", func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		for _, p := range s.posts {
			// Belum tayang dan bukan penulis: 404 agar keberadaannya tidak bocor.
			if p.ID == id && p.VisibleTo(viewerOf(r), s.now()) {
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(p)
				return
			}
		}
		http.NotFound(w, r)
	})
}
