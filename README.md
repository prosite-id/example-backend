# Example Backend (Go)

Backend API menggunakan Go standard library (`net/http`).

## Deploy & rilis produksi

- Image: `docker build -t example-backend .` (distroless, non-root, port dari env `PORT`, default `8080`).
- Health check hosting: `GET /health` → `200 {"ok":true}`.
- Rilis: `scripts/release.sh vX.Y.Z` menjalankan `go vet`, `go test`, build, lalu push image ke `$REGISTRY`.
  Variabel environment dijelaskan di `.env.example`; isi nilainya di secret CI/host.
- Domain: arahkan DNS (CNAME/A) ke host, dan terminasi TLS di reverse proxy/load balancer hosting.
- Berkas GitHub Actions sengaja tidak disertakan karena GitHub App tidak punya izin `workflows`;
  panggil `scripts/release.sh` dari pipeline CI yang dikelola secara manual.
