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
klien terlihat satu IP.

Pembatas hanya di memori dan jumlah key-nya dibatasi (10.000 per pembatas). Hitungan IP baru
dicatat setelah body valid dan slot verifikasi didapat, jadi permintaan murah (415/400/503) tidak
mengisi pembatas. Saat penuh, pembatas tidak pernah mengunci key baru: key tak terlindungi (IP,
email yang tidak terdaftar) dibuang dari yang paling tidak penting; hanya key email pengelola
terdaftar yang sedang terblokir yang tidak dibuang (jumlahnya terbatas, tidak bisa dibuat
sembarangan oleh penyerang). Konsekuensinya, penyerang yang membanjiri banyak IP bisa
menyingkirkan hitungan IP-nya sendiri; batas email dan batas verifikasi bersamaan tetap berlaku.

Keterbatasan: slot verifikasi (`503` bila penuh) bisa dijenuhkan oleh penyerang dari banyak blok IP
karena batas 30/menit berlaku per IP, bukan agregat. Ini kompromi untuk melindungi CPU; mitigasi
agregat (rate limit/WAF) sebaiknya dipasang di proxy.

Akun dibaca dari `MANAGERS_FILE` (lihat `.env.example`). Buat hash password dengan
`go run . hash-password < berkas-berisi-password`. Semua `password_hash` harus valid dan memakai
iterasi serta panjang hash yang sama (server menolak start bila tidak).
Sesi disimpan di memori (hilang saat restart).
