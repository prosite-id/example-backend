package main

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	statusDraft     = "draft"
	statusPublished = "published"
)

type Post struct {
	ID          int        `json:"id"`
	Title       string     `json:"title"`
	Body        string     `json:"body"`
	Status      string     `json:"status"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
	PublishedAt *time.Time `json:"published_at,omitempty"`
}

type postStore struct {
	mu     sync.Mutex
	nextID int
	posts  map[int]*Post
}

func newPostStore() *postStore {
	return &postStore{nextID: 1, posts: map[int]*Post{}}
}

type postInput struct {
	Title string `json:"title"`
	Body  string `json:"body"`
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

func decodePost(w http.ResponseWriter, r *http.Request) (postInput, bool) {
	var in postInput
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return in, false
	}
	in.Title = strings.TrimSpace(in.Title)
	if in.Title == "" {
		writeError(w, http.StatusBadRequest, "title is required")
		return in, false
	}
	return in, true
}

// lookup returns the post for the {id} path value; caller must hold s.mu.
func (s *postStore) lookup(w http.ResponseWriter, r *http.Request) *Post {
	id, err := strconv.Atoi(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid id")
		return nil
	}
	p := s.posts[id]
	if p == nil {
		writeError(w, http.StatusNotFound, "post not found")
	}
	return p
}

func (s *postStore) register(mux *http.ServeMux) {
	// Create a post; new posts are always saved as draft.
	mux.HandleFunc("POST /posts", func(w http.ResponseWriter, r *http.Request) {
		in, ok := decodePost(w, r)
		if !ok {
			return
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		now := time.Now().UTC()
		p := &Post{ID: s.nextID, Title: in.Title, Body: in.Body, Status: statusDraft, CreatedAt: now, UpdatedAt: now}
		s.nextID++
		s.posts[p.ID] = p
		writeJSON(w, http.StatusCreated, p)
	})

	mux.HandleFunc("GET /posts", func(w http.ResponseWriter, r *http.Request) {
		status := r.URL.Query().Get("status")
		s.mu.Lock()
		defer s.mu.Unlock()
		out := make([]Post, 0, len(s.posts))
		for id := 1; id < s.nextID; id++ {
			if p := s.posts[id]; p != nil && (status == "" || p.Status == status) {
				out = append(out, *p)
			}
		}
		writeJSON(w, http.StatusOK, out)
	})

	mux.HandleFunc("GET /posts/{id}", func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		if p := s.lookup(w, r); p != nil {
			writeJSON(w, http.StatusOK, p)
		}
	})

	// Update (also used to save a draft); status is unchanged.
	mux.HandleFunc("PUT /posts/{id}", func(w http.ResponseWriter, r *http.Request) {
		in, ok := decodePost(w, r)
		if !ok {
			return
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		p := s.lookup(w, r)
		if p == nil {
			return
		}
		p.Title, p.Body, p.UpdatedAt = in.Title, in.Body, time.Now().UTC()
		writeJSON(w, http.StatusOK, p)
	})

	mux.HandleFunc("POST /posts/{id}/publish", func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		p := s.lookup(w, r)
		if p == nil {
			return
		}
		if p.Status == statusPublished {
			writeError(w, http.StatusConflict, "post already published")
			return
		}
		now := time.Now().UTC()
		p.Status, p.PublishedAt, p.UpdatedAt = statusPublished, &now, now
		writeJSON(w, http.StatusOK, p)
	})
}
