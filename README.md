# Example Backend (Go)

Backend API menggunakan Go standard library (`net/http`).

## Autentikasi pengelola

- `POST /auth/login` — body `{"email","password"}`; sukses `200` + cookie sesi `session` (HttpOnly, SameSite=Lax)
- `GET /auth/me` — `200 {"email"}` bila sesi valid, selain itu `401`
- `POST /auth/logout` — menghapus sesi, `204`

Login hanya menerima `Content-Type: application/json` (selain itu `415`). Percobaan dibatasi
(`429` + `Retry-After`): 30/menit per IP, 5/15 menit per pasangan email+IP, dan 20/15 menit per
email dari semua IP. Verifikasi password yang berjalan bersamaan dibatasi (`503` bila penuh).
Maksimum 5 sesi aktif per email (yang tertua dibuang).

IP klien diambil dari alamat koneksi langsung; IPv6 dihitung per blok /64. Di balik reverse proxy,
set `TRUSTED_PROXIES` (CIDR/IP proxy) agar IP klien dibaca dari `X-Forwarded-For`; tanpa itu semua
klien terlihat satu IP. Pembatas hanya di memori: key yang sudah mencapai batas tidak pernah
dibuang, dan bila penuh oleh key terblokir, key baru ditolak sampai jendela berakhir.

Akun dibaca dari `MANAGERS_FILE` (lihat `.env.example`). Buat hash password dengan
`go run . hash-password < berkas-berisi-password`. Semua `password_hash` harus valid dan memakai
iterasi serta panjang hash yang sama (server menolak start bila tidak).
Sesi disimpan di memori (hilang saat restart).
