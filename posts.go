package main

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	statusDraft     = "draft"
	statusPublished = "published"

	maxRequestBytes = 256 << 10
	maxTitleRunes   = 200
	maxBodyBytes    = 100 << 10
	maxPostsPerOrg  = 1000
	maxPostsTotal   = 100000

	defaultLimit = 50
	maxLimit     = 100
)

// Autentikasi dilakukan di API gateway: gateway wajib memverifikasi pemanggil
// lalu menyetel header X-User-ID dan X-Org-ID (dan membuang header yang sama
// dari klien). Service ini mempercayai header tersebut dan membatasi semua
// akses per organisasi; tulisan milik organisasi lain dibalas 404.
const (
	headerUserID = "X-User-ID"
	headerOrgID  = "X-Org-ID"
)

type Post struct {
	ID          int        `json:"id"`
	OrgID       string     `json:"org_id"`
	OwnerID     string     `json:"owner_id"`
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
	perOrg map[string]int
}

func newPostStore() *postStore {
	return &postStore{nextID: 1, posts: map[int]*Post{}, perOrg: map[string]int{}}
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

// identity returns the caller's user and org IDs set by the gateway.
func identity(w http.ResponseWriter, r *http.Request) (user, org string, ok bool) {
	user = strings.TrimSpace(r.Header.Get(headerUserID))
	org = strings.TrimSpace(r.Header.Get(headerOrgID))
	if user == "" || org == "" {
		writeError(w, http.StatusUnauthorized, "missing identity")
		return "", "", false
	}
	return user, org, true
}

func decodePost(w http.ResponseWriter, r *http.Request) (postInput, bool) {
	var in postInput
	r.Body = http.MaxBytesReader(w, r.Body, maxRequestBytes)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	err := dec.Decode(&in)
	if err == nil {
		if _, err2 := dec.Token(); err2 != io.EOF {
			err = errors.New("trailing data")
		}
	}
	if err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			writeError(w, http.StatusRequestEntityTooLarge, "request body too large")
		} else {
			writeError(w, http.StatusBadRequest, "invalid JSON body")
		}
		return in, false
	}
	in.Title = strings.TrimSpace(in.Title)
	switch {
	case in.Title == "":
		writeError(w, http.StatusBadRequest, "title is required")
	case utf8.RuneCountInString(in.Title) > maxTitleRunes:
		writeError(w, http.StatusBadRequest, "title too long")
	case len(in.Body) > maxBodyBytes:
		writeError(w, http.StatusBadRequest, "body too long")
	default:
		return in, true
	}
	return in, false
}

// lookup returns the org's post for the {id} path value; caller must hold s.mu.
func (s *postStore) lookup(w http.ResponseWriter, r *http.Request, org string) *Post {
	id, err := strconv.Atoi(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid id")
		return nil
	}
	p := s.posts[id]
	if p == nil || p.OrgID != org {
		writeError(w, http.StatusNotFound, "post not found")
		return nil
	}
	return p
}

func intParam(r *http.Request, name string, def, min, max int) (int, bool) {
	v := r.URL.Query().Get(name)
	if v == "" {
		return def, true
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < min || n > max {
		return 0, false
	}
	return n, true
}

func (s *postStore) register(mux *http.ServeMux) {
	// Create a post; new posts are always saved as draft.
	mux.HandleFunc("POST /posts", func(w http.ResponseWriter, r *http.Request) {
		user, org, ok := identity(w, r)
		if !ok {
			return
		}
		in, ok := decodePost(w, r)
		if !ok {
			return
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.perOrg[org] >= maxPostsPerOrg || len(s.posts) >= maxPostsTotal {
			writeError(w, http.StatusTooManyRequests, "post quota reached")
			return
		}
		now := time.Now().UTC()
		p := &Post{ID: s.nextID, OrgID: org, OwnerID: user, Title: in.Title, Body: in.Body, Status: statusDraft, CreatedAt: now, UpdatedAt: now}
		s.nextID++
		s.posts[p.ID] = p
		s.perOrg[org]++
		writeJSON(w, http.StatusCreated, p)
	})

	mux.HandleFunc("GET /posts", func(w http.ResponseWriter, r *http.Request) {
		_, org, ok := identity(w, r)
		if !ok {
			return
		}
		status := r.URL.Query().Get("status")
		if status != "" && status != statusDraft && status != statusPublished {
			writeError(w, http.StatusBadRequest, "invalid status")
			return
		}
		limit, ok1 := intParam(r, "limit", defaultLimit, 1, maxLimit)
		offset, ok2 := intParam(r, "offset", 0, 0, maxPostsTotal)
		if !ok1 || !ok2 {
			writeError(w, http.StatusBadRequest, "invalid limit or offset")
			return
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		out := []Post{}
		skipped := 0
		for id := 1; id < s.nextID && len(out) < limit; id++ {
			p := s.posts[id]
			if p == nil || p.OrgID != org || (status != "" && p.Status != status) {
				continue
			}
			if skipped < offset {
				skipped++
				continue
			}
			out = append(out, *p)
		}
		writeJSON(w, http.StatusOK, out)
	})

	mux.HandleFunc("GET /posts/{id}", func(w http.ResponseWriter, r *http.Request) {
		_, org, ok := identity(w, r)
		if !ok {
			return
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		if p := s.lookup(w, r, org); p != nil {
			writeJSON(w, http.StatusOK, p)
		}
	})

	// Update a draft (also used to save a draft). Published posts are
	// immutable: there is no separate draft version of a live post.
	mux.HandleFunc("PUT /posts/{id}", func(w http.ResponseWriter, r *http.Request) {
		_, org, ok := identity(w, r)
		if !ok {
			return
		}
		in, ok := decodePost(w, r)
		if !ok {
			return
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		p := s.lookup(w, r, org)
		if p == nil {
			return
		}
		if p.Status == statusPublished {
			writeError(w, http.StatusConflict, "published post cannot be modified")
			return
		}
		p.Title, p.Body, p.UpdatedAt = in.Title, in.Body, time.Now().UTC()
		writeJSON(w, http.StatusOK, p)
	})

	mux.HandleFunc("POST /posts/{id}/publish", func(w http.ResponseWriter, r *http.Request) {
		_, org, ok := identity(w, r)
		if !ok {
			return
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		p := s.lookup(w, r, org)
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
