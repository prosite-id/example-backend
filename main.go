package main

import (
	"crypto/subtle"
	"encoding/json"
	"html"
	"io"
	"log"
	"net/http"
	"os"
	"strings"
)

func newMux() *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]bool{"ok": true})
	})
	mux.HandleFunc("GET /masuk", func(w http.ResponseWriter, r *http.Request) {
		renderLogin(w, http.StatusOK, "")
	})
	mux.HandleFunc("POST /masuk", handleLogin)
	return mux
}

const loginPage = `<!doctype html>
<html lang="id">
<head><meta charset="utf-8"><title>Masuk Pengelola</title></head>
<body>
<h1>Masuk Pengelola</h1>
{{ERROR}}
<form method="post" action="/masuk">
<label>Nama pengguna <input type="text" name="username" required></label>
<label>Kata sandi <input type="password" name="password" required></label>
<button type="submit">Masuk</button>
</form>
</body>
</html>`

func renderLogin(w http.ResponseWriter, status int, errMsg string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	msg := ""
	if errMsg != "" {
		msg = `<p role="alert">` + html.EscapeString(errMsg) + `</p>`
	}
	_, _ = io.WriteString(w, strings.Replace(loginPage, "{{ERROR}}", msg, 1))
}

// handleLogin memeriksa kredensial pengelola dari env ADMIN_USERNAME dan ADMIN_PASSWORD.
func handleLogin(w http.ResponseWriter, r *http.Request) {
	wantUser := os.Getenv("ADMIN_USERNAME")
	wantPass := os.Getenv("ADMIN_PASSWORD")
	user := r.FormValue("username")
	pass := r.FormValue("password")
	userOK := subtle.ConstantTimeCompare([]byte(user), []byte(wantUser)) == 1
	passOK := subtle.ConstantTimeCompare([]byte(pass), []byte(wantPass)) == 1
	if wantUser == "" || wantPass == "" || !userOK || !passOK {
		renderLogin(w, http.StatusUnauthorized, "Nama pengguna atau kata sandi salah.")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]bool{"ok": true})
}

func main() {
	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}
	log.Printf("listening on :%s", port)
	log.Fatal(http.ListenAndServe(":"+port, newMux()))
}
