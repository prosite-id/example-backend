package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Status yang valid untuk sebuah tulisan.
const (
	StatusDraf       = "draf"
	StatusTerbit     = "terbit"
	tulisanFileName  = "tulisan.json"
	tulisanSkemaVers = 1
)

var (
	ErrJudulKosong    = errors.New("judul wajib diisi")
	ErrStatusInvalid  = errors.New("status harus 'draf' atau 'terbit'")
	ErrTidakDitemukan = errors.New("tulisan tidak ditemukan")
)

// Tulisan adalah skema satu baris data tulisan.
type Tulisan struct {
	ID        int       `json:"id"`
	Judul     string    `json:"judul"`
	Isi       string    `json:"isi"`
	Status    string    `json:"status"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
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
	if s.data.Tulisan == nil {
		s.data.Tulisan = []Tulisan{}
	}
	if s.data.NextID < 1 {
		s.data.NextID = 1
	}
	return s, nil
}

func (s *TulisanStore) simpan() error {
	raw, err := json.MarshalIndent(s.data, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

// List mengembalikan salinan semua tulisan.
func (s *TulisanStore) List() []Tulisan {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Tulisan, len(s.data.Tulisan))
	copy(out, s.data.Tulisan)
	return out
}

// Get mengambil tulisan berdasarkan id.
func (s *TulisanStore) Get(id int) (Tulisan, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, t := range s.data.Tulisan {
		if t.ID == id {
			return t, nil
		}
	}
	return Tulisan{}, ErrTidakDitemukan
}

// Create memvalidasi dan menyimpan tulisan baru. Status kosong menjadi "draf".
func (s *TulisanStore) Create(judul, isi, status string) (Tulisan, error) {
	judul = strings.TrimSpace(judul)
	if judul == "" {
		return Tulisan{}, ErrJudulKosong
	}
	if status == "" {
		status = StatusDraf
	}
	if status != StatusDraf && status != StatusTerbit {
		return Tulisan{}, ErrStatusInvalid
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now().UTC()
	t := Tulisan{
		ID:        s.data.NextID,
		Judul:     judul,
		Isi:       isi,
		Status:    status,
		CreatedAt: now,
		UpdatedAt: now,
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
