package main

import (
	"encoding/json"
	"fmt"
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
	return mux
}

func main() {
	if len(os.Args) > 1 && os.Args[1] == "hash-password" {
		// Membaca password dari stdin: go run . hash-password < pw.txt
		pw, err := io.ReadAll(io.LimitReader(os.Stdin, 1<<10))
		if err != nil {
			log.Fatal(err)
		}
		h, err := hashPassword(strings.TrimRight(string(pw), "\r\n"), defaultIter)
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
	log.Fatal(http.ListenAndServe(":"+port, mux))
}
