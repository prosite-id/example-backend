# Example Backend (Go)

Backend API menggunakan Go standard library (`net/http`).

## Endpoint

- `GET /health`
- `GET /tulisan?limit=&offset=` — limit 1..100 (default 20); total ada di header `X-Total-Count`
- `GET /tulisan/{id}`
- `POST /tulisan` — body `{"judul","isi","status"}` (`status`: `draf` (default) atau `terbit`); judul maks 200 karakter, isi maks 20000 byte, maks 1000 tulisan (507 bila penuh), body maks 256 KiB (413)

Data tulisan disimpan di `$DATA_DIR/tulisan.json` (lihat `.env.example`).
