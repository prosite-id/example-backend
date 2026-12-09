package main

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
)

// maxBody dibuat longgar terhadap MaxIsi karena escaping JSON bisa membesarkan isi.
const maxBody = 256 << 10

// organisasiBawaan dipakai sampai autentikasi menyediakan organisasi pemanggil.
const organisasiBawaan = ""

// intQuery membaca query integer non-negatif; kosong memakai bawaan.
func intQuery(r *http.Request, nama string, bawaan int) (int, bool) {
	v := r.URL.Query().Get(nama)
	if v == "" {
		return bawaan, true
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 0 {
		return 0, false
	}
	return n, true
}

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
		limit, ok := intQuery(r, "limit", BatasBawaan)
		if !ok || limit < 1 || limit > BatasMaks {
			writeError(w, http.StatusBadRequest, "limit harus 1.."+strconv.Itoa(BatasMaks))
			return
		}
		offset, ok := intQuery(r, "offset", 0)
		if !ok {
			writeError(w, http.StatusBadRequest, "offset tidak valid")
			return
		}
		hasil, total := store.List(organisasiBawaan, offset, limit)
		w.Header().Set("X-Total-Count", strconv.Itoa(total))
		writeJSON(w, http.StatusOK, hasil)
	})

	mux.HandleFunc("GET /tulisan/{id}", func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.Atoi(r.PathValue("id"))
		if err != nil {
			writeError(w, http.StatusBadRequest, "id tidak valid")
			return
		}
		t, err := store.Get(organisasiBawaan, id)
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
		r.Body = http.MaxBytesReader(w, r.Body, maxBody)
		dec := json.NewDecoder(r.Body)
		dec.DisallowUnknownFields()
		err := dec.Decode(&in)
		if err == nil && dec.Decode(&struct{}{}) != io.EOF {
			err = errors.New("data tambahan setelah JSON")
		}
		if err != nil {
			var tooBig *http.MaxBytesError
			if errors.As(err, &tooBig) {
				writeError(w, http.StatusRequestEntityTooLarge, "body terlalu besar")
				return
			}
			writeError(w, http.StatusBadRequest, "body JSON tidak valid")
			return
		}
		t, err := store.Create(organisasiBawaan, in.Judul, in.Isi, in.Status)
		switch {
		case errors.Is(err, ErrJudulKosong), errors.Is(err, ErrJudulPanjang),
			errors.Is(err, ErrIsiPanjang), errors.Is(err, ErrStatusInvalid):
			writeError(w, http.StatusBadRequest, err.Error())
			return
		case errors.Is(err, ErrPenuh):
			writeError(w, http.StatusInsufficientStorage, err.Error())
			return
		}
		if err != nil {
			writeError(w, http.StatusInternalServerError, "terjadi kesalahan")
			return
		}
		writeJSON(w, http.StatusCreated, t)
	})
}
