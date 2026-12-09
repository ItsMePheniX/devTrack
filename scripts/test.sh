#!/usr/bin/env bash
# Runs all Go tests against a throwaway Postgres in Podman.
#
#   ./scripts/test.sh [go test args]     (or: make test)
#
# The container uses a RAM disk (tmpfs) for speed, listens only on
# 127.0.0.1:55432, and is removed when the script exits, even on failure.
# Extra arguments go to "go test", e.g.  ./scripts/test.sh -run TestAuthFlow -v
set -euo pipefail

cd "$(dirname "$0")/../backend"

container=devtrack-test-postgres
podman rm -f "$container" >/dev/null 2>&1 || true
trap 'podman rm -f "$container" >/dev/null 2>&1 || true' EXIT

echo "==> starting throwaway Postgres (podman)"
podman run -d --rm --name "$container" \
  -e POSTGRES_USER=test -e POSTGRES_PASSWORD=test -e POSTGRES_DB=test \
  -p 127.0.0.1:55432:5432 --tmpfs /var/lib/postgresql/data \
  docker.io/library/postgres:17 >/dev/null

for i in $(seq 1 30); do
  if podman exec "$container" pg_isready -U test -d test >/dev/null 2>&1; then break; fi
  if [[ $i -eq 30 ]]; then echo "Postgres did not become ready"; podman logs "$container"; exit 1; fi
  sleep 1
done

export TEST_DATABASE_URL="postgres://test:test@127.0.0.1:55432/test?sslmode=disable"
echo "==> go test -race ${*:-./...}"
if [[ $# -eq 0 ]]; then
  go test -race -count=1 ./...
else
  go test -race -count=1 "$@" ./...
fi
