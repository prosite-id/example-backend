package main

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strings"
	"time"
)

func newMux() *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]bool{"ok": true})
	})
	return mux
}

const maxPasswordInput = 1 << 10

// readPassword membaca password dari r; masukan lebih dari maxPasswordInput
// byte ditolak (bukan dipotong diam-diam) agar hash sesuai yang dimaksud operator.
func readPassword(r io.Reader) (string, error) {
	pw, err := io.ReadAll(io.LimitReader(r, maxPasswordInput+1))
	if err != nil {
		return "", err
	}
	if len(pw) > maxPasswordInput {
		return "", fmt.Errorf("password melebihi %d byte", maxPasswordInput)
	}
	return strings.TrimRight(string(pw), "\r\n"), nil
}

func newServer(port string, h http.Handler) *http.Server {
	return &http.Server{
		Addr:              ":" + port,
		Handler:           h,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
}

func main() {
	if len(os.Args) > 1 && os.Args[1] == "hash-password" {
		// Membaca password dari stdin: go run . hash-password < pw.txt
		pw, err := readPassword(os.Stdin)
		if err != nil {
			log.Fatal(err)
		}
		if pw == "" {
			log.Fatal("password kosong")
		}
		h, err := hashPassword(pw, defaultIter)
		if err != nil {
			log.Fatal(err)
		}
		fmt.Println(h)
		return
	}
	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}
	auth, err := authFromEnv()
	if err != nil {
		log.Fatal(err)
	}
	mux := newMux()
	registerAuth(mux, auth)
	log.Printf("listening on :%s", port)
	log.Fatal(newServer(port, mux).ListenAndServe())
}
