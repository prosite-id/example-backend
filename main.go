package main

import (
	"encoding/json"
	"log"
	"net/http"
	"os"
)

func newMux(postsPath string, tokens map[string]string) *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /posts", listPostsHandler(postsPath, tokens))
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
	postsPath := os.Getenv("POSTS_FILE")
	if postsPath == "" {
		postsPath = "data/posts.json"
	}
	log.Printf("listening on :%s", port)
	log.Fatal(http.ListenAndServe(":"+port, newMux(postsPath, parseTokens(os.Getenv("POSTS_TOKENS")))))
}
