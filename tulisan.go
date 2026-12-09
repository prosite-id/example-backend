package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// Status yang valid untuk sebuah tulisan.
const (
	StatusDraf       = "draf"
	StatusTerbit     = "terbit"
	tulisanFileName  = "tulisan.json"
	tulisanSkemaVers = 1
)

// Batas data supaya disk dan memori tidak membengkak.
const (
	MaxJudul    = 200   // karakter
	MaxIsi      = 20000 // byte
	MaxTulisan  = 1000  // jumlah tulisan per store
	BatasBawaan = 20    // limit bawaan GET /tulisan
	BatasMaks   = 100   // limit maksimum GET /tulisan
)

var (
	ErrJudulKosong    = errors.New("judul wajib diisi")
	ErrJudulPanjang   = fmt.Errorf("judul maksimal %d karakter", MaxJudul)
	ErrIsiPanjang     = fmt.Errorf("isi maksimal %d byte", MaxIsi)
	ErrStatusInvalid  = errors.New("status harus 'draf' atau 'terbit'")
	ErrTidakDitemukan = errors.New("tulisan tidak ditemukan")
	ErrPenuh          = fmt.Errorf("jumlah tulisan sudah mencapai batas %d", MaxTulisan)
)

// Tulisan adalah skema satu baris data tulisan.
// OrganisasiID dikosongkan sampai autentikasi tersedia; Get/List selalu
// menyaring berdasarkan nilai ini.
type Tulisan struct {
	ID           int       `json:"id"`
	OrganisasiID string    `json:"organisasi_id"`
	Judul        string    `json:"judul"`
	Isi          string    `json:"isi"`
	Status       string    `json:"status"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

// tulisanBerkas adalah format penyimpanan di disk.
type tulisanBerkas struct {
	Versi   int       `json:"versi"`
	NextID  int       `json:"next_id"`
	Tulisan []Tulisan `json:"tulisan"`
}

// TulisanStore menyimpan tulisan pada satu berkas JSON.
type TulisanStore struct {
	mu   sync.Mutex
	path string
	data tulisanBerkas
}

// NewTulisanStore membuka (atau menyiapkan) store pada folder dir.
func NewTulisanStore(dir string) (*TulisanStore, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	s := &TulisanStore{
		path: filepath.Join(dir, tulisanFileName),
		data: tulisanBerkas{Versi: tulisanSkemaVers, NextID: 1, Tulisan: []Tulisan{}},
	}
	raw, err := os.ReadFile(s.path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return s, nil
	case err != nil:
		return nil, err
	}
	if err := json.Unmarshal(raw, &s.data); err != nil {
		return nil, err
	}
	if err := s.validasiMuat(); err != nil {
		return nil, fmt.Errorf("%s: %w", s.path, err)
	}
	return s, nil
}

// validasiMuat memeriksa isi berkas yang baru dimuat dan memperbaiki next_id.
func (s *TulisanStore) validasiMuat() error {
	if s.data.Versi != tulisanSkemaVers {
		return fmt.Errorf("versi skema %d tidak didukung", s.data.Versi)
	}
	if s.data.Tulisan == nil {
		s.data.Tulisan = []Tulisan{}
	}
	if len(s.data.Tulisan) > MaxTulisan {
		return ErrPenuh
	}
	seen := make(map[int]bool, len(s.data.Tulisan))
	maxID := 0
	for _, t := range s.data.Tulisan {
		if t.ID < 1 || seen[t.ID] {
			return fmt.Errorf("id tulisan tidak valid atau ganda: %d", t.ID)
		}
		seen[t.ID] = true
		maxID = max(maxID, t.ID)
	}
	s.data.NextID = max(s.data.NextID, maxID+1, 1)
	return nil
}

// simpan menulis berkas lewat berkas sementara + fsync + rename.
func (s *TulisanStore) simpan() error {
	raw, err := json.MarshalIndent(s.data, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	if _, err := f.Write(raw); err != nil {
		f.Close()
		os.Remove(tmp)
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, s.path); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}

// List mengembalikan salinan tulisan milik organisasi, mulai dari offset
// sebanyak-banyaknya limit, beserta total seluruh tulisan organisasi itu.
func (s *TulisanStore) List(organisasiID string, offset, limit int) ([]Tulisan, int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	milik := make([]Tulisan, 0, len(s.data.Tulisan))
	for _, t := range s.data.Tulisan {
		if t.OrganisasiID == organisasiID {
			milik = append(milik, t)
		}
	}
	total := len(milik)
	if offset < 0 || offset > total {
		offset = total
	}
	akhir := total
	if limit >= 0 && limit < total-offset {
		akhir = offset + limit
	}
	return milik[offset:akhir], total
}

// Get mengambil tulisan berdasarkan id milik organisasi.
func (s *TulisanStore) Get(organisasiID string, id int) (Tulisan, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, t := range s.data.Tulisan {
		if t.ID == id && t.OrganisasiID == organisasiID {
			return t, nil
		}
	}
	return Tulisan{}, ErrTidakDitemukan
}

// Create memvalidasi dan menyimpan tulisan baru. Status kosong menjadi "draf".
func (s *TulisanStore) Create(organisasiID, judul, isi, status string) (Tulisan, error) {
	judul = strings.TrimSpace(judul)
	if judul == "" {
		return Tulisan{}, ErrJudulKosong
	}
	if utf8.RuneCountInString(judul) > MaxJudul {
		return Tulisan{}, ErrJudulPanjang
	}
	if len(isi) > MaxIsi {
		return Tulisan{}, ErrIsiPanjang
	}
	if status == "" {
		status = StatusDraf
	}
	if status != StatusDraf && status != StatusTerbit {
		return Tulisan{}, ErrStatusInvalid
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.data.Tulisan) >= MaxTulisan {
		return Tulisan{}, ErrPenuh
	}
	now := time.Now().UTC()
	t := Tulisan{
		ID:           s.data.NextID,
		OrganisasiID: organisasiID,
		Judul:        judul,
		Isi:          isi,
		Status:       status,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	s.data.NextID++
	s.data.Tulisan = append(s.data.Tulisan, t)
	if err := s.simpan(); err != nil {
		s.data.NextID--
		s.data.Tulisan = s.data.Tulisan[:len(s.data.Tulisan)-1]
		return Tulisan{}, err
	}
	return t, nil
}
