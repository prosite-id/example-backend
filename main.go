package main

import (
	"encoding/json"
	"log"
	"net/http"
	"os"
)

// uiKitHTML adalah UI kit sementara: token identitas visual (warna, tipografi)
// beserta contoh komponen dasar.
const uiKitHTML = `<!doctype html>
<html lang="id">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>UI Kit Sementara</title>
<style>
:root {
  --color-primary: #1d4ed8;
  --color-primary-contrast: #ffffff;
  --color-surface: #ffffff;
  --color-background: #f3f4f6;
  --color-text: #111827;
  --radius: 8px;
  --font-sans: system-ui, -apple-system, "Segoe UI", Roboto, sans-serif;
}
body { margin: 0; padding: 2rem; background: var(--color-background); color: var(--color-text); font-family: var(--font-sans); }
h1 { color: var(--color-primary); }
.card { background: var(--color-surface); border-radius: var(--radius); padding: 1rem; margin-bottom: 1rem; }
.btn { background: var(--color-primary); color: var(--color-primary-contrast); border: 0; border-radius: var(--radius); padding: .5rem 1rem; font: inherit; cursor: pointer; }
.input { border: 1px solid var(--color-text); border-radius: var(--radius); padding: .5rem; font: inherit; }
</style>
</head>
<body>
<h1>UI Kit Sementara</h1>
<div class="card"><p>Kartu contoh dengan identitas visual.</p></div>
<button class="btn" type="button">Tombol</button>
<input class="input" type="text" placeholder="Input teks" aria-label="Input teks">
</body>
</html>
`

func newMux() *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /ui-kit", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(uiKitHTML))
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
