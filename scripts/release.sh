#!/bin/sh
# Rilis produksi: vet, test, build image, lalu push ke registry.
# Pemakaian: scripts/release.sh vX.Y.Z
# Environment: REGISTRY, REGISTRY_USER, REGISTRY_TOKEN (lihat .env.example)
set -eu

VERSION="${1:?pemakaian: scripts/release.sh vX.Y.Z}"
: "${REGISTRY:?REGISTRY belum diset}"
: "${REGISTRY_USER:?REGISTRY_USER belum diset}"
: "${REGISTRY_TOKEN:?REGISTRY_TOKEN belum diset}"

case "$VERSION" in
  v[0-9]*.[0-9]*.[0-9]*) ;;
  *) echo "versi harus berformat vX.Y.Z" >&2; exit 1 ;;
esac

IMAGE="$REGISTRY/example-backend"

go vet ./...
go test ./...

docker build -t "$IMAGE:$VERSION" -t "$IMAGE:latest" .
printf '%s' "$REGISTRY_TOKEN" | docker login "${REGISTRY%%/*}" -u "$REGISTRY_USER" --password-stdin
docker push "$IMAGE:$VERSION"
docker push "$IMAGE:latest"
