# Example Backend (Go)

Backend API menggunakan Go standard library (`net/http`).

## Panduan Singkat Pengelola

### Prasyarat
- Go >= 1.22

### Menjalankan
```sh
go run .
```
Server berjalan di `:PORT`.

### Konfigurasi
| Variabel | Default | Keterangan |
|----------|---------|------------|
| `PORT`   | `8080`  | Port yang di-bind server |

Jangan menyimpan kredensial di kode; baca dari environment variable.

### Endpoint
| Method | Path      | Respons                |
|--------|-----------|------------------------|
| GET    | `/health` | `200 {"ok":true}`      |

Endpoint `/health` dapat dipakai untuk pemeriksaan kesehatan (monitoring/load balancer) dan harus dipertahankan.

### Pemeriksaan sebelum rilis
```sh
go vet ./...
go test ./...
```

## Catatan Serah Terima
- Seluruh kode ada di `main.go` (`newMux()` mendaftarkan route, `main()` membaca `PORT`); test ada di `main_test.go`.
- Konvensi repo ada di `CLAUDE.md`.
- Pemeriksaan CI didefinisikan di `.prosite/ci.json` (`go vet`, `go test`).
- Saat ini belum ada penyimpanan data atau endpoint selain `/health`.
