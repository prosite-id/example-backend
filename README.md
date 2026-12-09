# Example Backend (Go)

Backend API menggunakan Go standard library (`net/http`).

## Autentikasi pengelola

- `POST /auth/login` — body `{"email","password"}`; sukses `200` + cookie sesi `session` (HttpOnly, SameSite=Lax)
- `GET /auth/me` — `200 {"email"}` bila sesi valid, selain itu `401`
- `POST /auth/logout` — menghapus sesi, `204`

Login hanya menerima `Content-Type: application/json` (selain itu `415`). Percobaan dibatasi
30/menit per IP dan 5/15 menit per email (`429` + `Retry-After`); verifikasi password yang
berjalan bersamaan dibatasi (`503` bila penuh). Maksimum 5 sesi aktif per email (yang tertua
dibuang). Batas per IP memakai alamat koneksi langsung (bukan `X-Forwarded-For`), jadi di balik
reverse proxy semua klien terlihat satu IP.

Akun dibaca dari `MANAGERS_FILE` (lihat `.env.example`). Buat hash password dengan
`go run . hash-password < berkas-berisi-password`. Semua `password_hash` harus valid dan memakai jumlah iterasi yang sama (server menolak start bila tidak).
Sesi disimpan di memori (hilang saat restart).
