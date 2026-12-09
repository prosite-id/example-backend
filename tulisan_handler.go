package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
)

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

func registerTulisan(mux *http.ServeMux, store *TulisanStore) {
	mux.HandleFunc("GET /tulisan", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, store.List())
	})

	mux.HandleFunc("GET /tulisan/{id}", func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.Atoi(r.PathValue("id"))
		if err != nil {
			writeError(w, http.StatusBadRequest, "id tidak valid")
			return
		}
		t, err := store.Get(id)
		if errors.Is(err, ErrTidakDitemukan) {
			writeError(w, http.StatusNotFound, err.Error())
			return
		}
		if err != nil {
			writeError(w, http.StatusInternalServerError, "terjadi kesalahan")
			return
		}
		writeJSON(w, http.StatusOK, t)
	})

	mux.HandleFunc("POST /tulisan", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Judul  string `json:"judul"`
			Isi    string `json:"isi"`
			Status string `json:"status"`
		}
		r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			writeError(w, http.StatusBadRequest, "body JSON tidak valid")
			return
		}
		t, err := store.Create(in.Judul, in.Isi, in.Status)
		if errors.Is(err, ErrJudulKosong) || errors.Is(err, ErrStatusInvalid) {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if err != nil {
			writeError(w, http.StatusInternalServerError, "terjadi kesalahan")
			return
		}
		writeJSON(w, http.StatusCreated, t)
	})
}
