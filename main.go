package main

import (
	"encoding/json"
	"html/template"
	"log"
	"net/http"
	"os"
)

type Post struct {
	ID      int    `json:"id"`
	Title   string `json:"title"`
	Excerpt string `json:"excerpt"`
	Date    string `json:"date"`
}

var posts = []Post{
	{ID: 1, Title: "Selamat Datang", Excerpt: "Tulisan pertama di blog ini.", Date: "2026-01-05"},
	{ID: 2, Title: "Catatan Go", Excerpt: "Membangun server HTTP dengan net/http.", Date: "2026-02-10"},
}

var homeTmpl = template.Must(template.New("home").Parse(`<!doctype html>
<html lang="id"><head><meta charset="utf-8"><title>Beranda</title></head>
<body><h1>Daftar Tulisan</h1>
{{if .}}<ul>{{range .}}<li><h2>{{.Title}}</h2><small>{{.Date}}</small><p>{{.Excerpt}}</p></li>{{end}}</ul>
{{else}}<p>Belum ada tulisan.</p>{{end}}
</body></html>
`))

func newMux() *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_ = homeTmpl.Execute(w, posts)
	})
	mux.HandleFunc("GET /posts", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(posts)
	})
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
