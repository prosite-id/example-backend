package main

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"strconv"
	"strings"
)

const (
	defaultLimit = 50
	maxLimit     = 100
	maxFileSize  = 5 << 20 // 5 MiB
)

type Post struct {
	ID     int    `json:"id"`
	OrgID  string `json:"org_id"`
	Title  string `json:"title"`
	Status string `json:"status"`
}

var validStatuses = map[string]bool{"draft": true, "published": true, "archived": true}

// parseTokens mengurai "token1=orgA,token2=orgB" menjadi peta token -> organisasi.
func parseTokens(s string) map[string]string {
	tokens := map[string]string{}
	for _, pair := range strings.Split(s, ",") {
		tok, org, ok := strings.Cut(strings.TrimSpace(pair), "=")
		if ok && tok != "" && org != "" {
			tokens[tok] = org
		}
	}
	return tokens
}

// orgForRequest mengembalikan organisasi pemilik bearer token, atau false bila tidak valid.
func orgForRequest(r *http.Request, tokens map[string]string) (string, bool) {
	got, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || got == "" {
		return "", false
	}
	for tok, org := range tokens {
		if subtle.ConstantTimeCompare([]byte(tok), []byte(got)) == 1 {
			return org, true
		}
	}
	return "", false
}

func writeError(w http.ResponseWriter, code int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": msg})
}

// loadPosts membaca daftar tulisan dari file JSON; file yang belum ada dianggap kosong.
func loadPosts(path string) ([]Post, error) {
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return []Post{}, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if st, err := f.Stat(); err != nil || st.Size() > maxFileSize {
		return nil, errors.New("posts file unreadable or too large")
	}
	posts := []Post{}
	if err := json.NewDecoder(f).Decode(&posts); err != nil {
		return nil, err
	}
	return posts, nil
}

func intParam(r *http.Request, name string, def int) (int, bool) {
	v := r.URL.Query().Get(name)
	if v == "" {
		return def, true
	}
	n, err := strconv.Atoi(v)
	return n, err == nil && n >= 0
}

// listPostsHandler melayani GET /posts: wajib bearer token Pengelola, hanya
// mengembalikan tulisan organisasi pemilik token, filter ?status=, paginasi limit/offset.
func listPostsHandler(path string, tokens map[string]string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		org, ok := orgForRequest(r, tokens)
		if !ok {
			writeError(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		status := r.URL.Query().Get("status")
		if status != "" && !validStatuses[status] {
			writeError(w, http.StatusBadRequest, "invalid status")
			return
		}
		limit, ok1 := intParam(r, "limit", defaultLimit)
		offset, ok2 := intParam(r, "offset", 0)
		if !ok1 || !ok2 || limit == 0 || limit > maxLimit {
			writeError(w, http.StatusBadRequest, "invalid limit or offset")
			return
		}
		posts, err := loadPosts(path)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "failed to load posts")
			return
		}
		out := []Post{}
		skipped := 0
		for _, p := range posts {
			if p.OrgID != org || (status != "" && p.Status != status) {
				continue
			}
			if skipped < offset {
				skipped++
				continue
			}
			if len(out) == limit {
				break
			}
			out = append(out, p)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(out)
	}
}
