package main

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"sync"
)

type Post struct {
	ID    int    `json:"id"`
	Title string `json:"title"`
	Body  string `json:"body"`
}

type postStore struct {
	mu     sync.Mutex
	nextID int
	posts  map[int]Post
}

func newPostStore() *postStore {
	return &postStore{nextID: 1, posts: map[int]Post{}}
}

const writePage = `<!doctype html>
<html lang="id">
<head><meta charset="utf-8"><title>Tulis Tulisan</title></head>
<body>
<h1 id="heading">Tulis Tulisan</h1>
<form id="post-form">
<input name="title" placeholder="Judul" required>
<textarea name="body" placeholder="Isi tulisan" required></textarea>
<button type="submit">Simpan</button>
</form>
<script>
const id = new URLSearchParams(location.search).get("id");
const form = document.getElementById("post-form");
if (id) {
  document.getElementById("heading").textContent = "Ubah Tulisan";
  fetch("/posts/" + encodeURIComponent(id)).then(r => r.json()).then(p => {
    form.title.value = p.title;
    form.body.value = p.body;
  });
}
form.addEventListener("submit", async e => {
  e.preventDefault();
  const res = await fetch(id ? "/posts/" + encodeURIComponent(id) : "/posts", {
    method: id ? "PUT" : "POST",
    headers: {"Content-Type": "application/json"},
    body: JSON.stringify({title: form.title.value, body: form.body.value}),
  });
  if (!res.ok) { alert("Gagal menyimpan"); return; }
  const p = await res.json();
  location.search = "?id=" + p.id;
});
</script>
</body>
</html>`

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func decodePost(w http.ResponseWriter, r *http.Request) (Post, bool) {
	var p Post
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	if err := json.NewDecoder(r.Body).Decode(&p); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
		return p, false
	}
	p.Title = strings.TrimSpace(p.Title)
	p.Body = strings.TrimSpace(p.Body)
	if p.Title == "" || p.Body == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "title and body are required"})
		return p, false
	}
	return p, true
}

func (s *postStore) register(mux *http.ServeMux) {
	mux.HandleFunc("GET /write", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(writePage))
	})

	mux.HandleFunc("POST /posts", func(w http.ResponseWriter, r *http.Request) {
		p, ok := decodePost(w, r)
		if !ok {
			return
		}
		s.mu.Lock()
		p.ID = s.nextID
		s.nextID++
		s.posts[p.ID] = p
		s.mu.Unlock()
		writeJSON(w, http.StatusCreated, p)
	})

	mux.HandleFunc("GET /posts/{id}", func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.Atoi(r.PathValue("id"))
		s.mu.Lock()
		p, found := s.posts[id]
		s.mu.Unlock()
		if err != nil || !found {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "not found"})
			return
		}
		writeJSON(w, http.StatusOK, p)
	})

	mux.HandleFunc("PUT /posts/{id}", func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.Atoi(r.PathValue("id"))
		if err != nil {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "not found"})
			return
		}
		in, ok := decodePost(w, r)
		if !ok {
			return
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		if _, found := s.posts[id]; !found {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "not found"})
			return
		}
		in.ID = id
		s.posts[id] = in
		writeJSON(w, http.StatusOK, in)
	})
}
