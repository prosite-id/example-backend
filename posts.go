package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
)

type Post struct {
	ID     int    `json:"id"`
	Title  string `json:"title"`
	Status string `json:"status"`
}

var validStatuses = map[string]bool{"draft": true, "published": true, "archived": true}

// loadPosts membaca daftar tulisan dari file JSON; file yang belum ada dianggap kosong.
func loadPosts(path string) ([]Post, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return []Post{}, nil
	}
	if err != nil {
		return nil, err
	}
	posts := []Post{}
	if err := json.Unmarshal(b, &posts); err != nil {
		return nil, err
	}
	return posts, nil
}

// listPostsHandler melayani GET /posts dengan filter opsional ?status=.
func listPostsHandler(path string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		status := r.URL.Query().Get("status")
		if status != "" && !validStatuses[status] {
			http.Error(w, `{"error":"invalid status"}`, http.StatusBadRequest)
			return
		}
		posts, err := loadPosts(path)
		if err != nil {
			http.Error(w, `{"error":"failed to load posts"}`, http.StatusInternalServerError)
			return
		}
		out := []Post{}
		for _, p := range posts {
			if status == "" || p.Status == status {
				out = append(out, p)
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(out)
	}
}
