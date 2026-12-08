# Example Backend (Golang)

## Tech Stack
- Bahasa: Go (>= 1.22)
- HTTP Server: standard library `net/http` (`http.NewServeMux`)
- Penyimpanan data: file JSON lokal di folder `data/` atau SQLite/PostgreSQL sesuai kebutuhan task
- Testing: `go test ./...` (`net/http/httptest`)
- Linting/Static check: `go vet ./...`

## Konvensi
- Port diambil dari env `PORT` (default `8080`), bind ke `:PORT`
- Pertahankan endpoint `GET /health` mengembalikan `200 {"ok":true}`
- Jangan tulis kredensial di kode; baca dari environment variable
