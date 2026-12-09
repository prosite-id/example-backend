package main

import (
	"encoding/json"
	"net/http"
)

type Post struct {
	Slug   string `json:"slug"`
	Title  string `json:"title"`
	Author string `json:"author"`
	Body   string `json:"body"`
}

var posts = []Post{
	{Slug: "halo-dunia", Title: "Halo Dunia", Author: "Admin", Body: "Selamat datang di tulisan pertama."},
	{Slug: "belajar-go", Title: "Belajar Go", Author: "Admin", Body: "Go adalah bahasa yang sederhana dan cepat."},
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func listPosts(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, posts)
}

func getPost(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	for _, p := range posts {
		if p.Slug == slug {
			writeJSON(w, http.StatusOK, p)
			return
		}
	}
	writeJSON(w, http.StatusNotFound, map[string]string{"error": "tulisan tidak ditemukan"})
}
