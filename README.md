# Example Backend (Go)

Backend API menggunakan Go standard library (`net/http`).

## Endpoint

- `GET /health`
- `GET /tulisan`, `GET /tulisan/{id}`
- `POST /tulisan` — body `{"judul","isi","status"}` (`status`: `draf` (default) atau `terbit`)

Data tulisan disimpan di `$DATA_DIR/tulisan.json` (lihat `.env.example`).
