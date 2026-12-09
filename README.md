# Example Backend (Go)

Backend API menggunakan Go standard library (`net/http`).

## Autentikasi pengelola

- `POST /auth/login` — body `{"email","password"}`; sukses `200` + cookie sesi `session` (HttpOnly, SameSite=Lax)
- `GET /auth/me` — `200 {"email"}` bila sesi valid, selain itu `401`
- `POST /auth/logout` — menghapus sesi, `204`

Akun dibaca dari `MANAGERS_FILE` (lihat `.env.example`). Buat hash password dengan
`go run . hash-password < berkas-berisi-password`. Sesi disimpan di memori (hilang saat restart).
