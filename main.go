package main

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"os"
	"sort"
	"time"
)

type Post struct {
	ID          string    `json:"id"`
	Title       string    `json:"title"`
	Body        string    `json:"body"`
	Status      string    `json:"status"`
	PublishedAt time.Time `json:"published_at"`
}

// listPublished membaca berkas JSON, menyaring status "published", urut terbaru.
func listPublished(path string) ([]Post, error) {
	posts := []Post{}
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return posts, nil
	}
	if err != nil {
		return nil, err
	}
	var all []Post
	if err := json.Unmarshal(raw, &all); err != nil {
		return nil, err
	}
	for _, p := range all {
		if p.Status == "published" {
			posts = append(posts, p)
		}
	}
	sort.SliceStable(posts, func(i, j int) bool {
		return posts[i].PublishedAt.After(posts[j].PublishedAt)
	})
	return posts, nil
}

func postsHandler(path string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		posts, err := listPublished(path)
		w.Header().Set("Content-Type", "application/json")
		if err != nil {
			log.Printf("read posts: %v", err)
			w.WriteHeader(http.StatusInternalServerError)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": "internal error"})
			return
		}
		_ = json.NewEncoder(w).Encode(posts)
	}
}

func newMux() *http.ServeMux {
	return newMuxWithPosts(postsPath())
}

func postsPath() string {
	if p := os.Getenv("POSTS_FILE"); p != "" {
		return p
	}
	return "data/posts.json"
}

func newMuxWithPosts(path string) *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /posts", postsHandler(path))
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]bool{"ok": true})
	})
	return mux
}

func main() {
	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}
	log.Printf("listening on :%s", port)
	log.Fatal(http.ListenAndServe(":"+port, newMux()))
}
