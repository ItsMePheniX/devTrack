#!/usr/bin/env bash
# End-to-end test: builds both images, starts them in a throwaway pod and
# runs the Playwright tests against the built frontend, the way users get it.
#
#   ./scripts/e2e.sh [playwright args]     (or: make e2e)
#
# The pod "devtrack-e2e" has its own name, its own port (127.0.0.1:18080) and
# a RAM-disk database, so it never touches the pod from "make up" or its
# data. It is removed when the script exits, even on failure.
set -euo pipefail

root="$(cd "$(dirname "$0")/.." && pwd)"
pod=devtrack-e2e
port=18080
base_url="http://127.0.0.1:$port"

step() { printf '\n==> %s\n' "$*"; }

cleanup() { podman pod rm -f "$pod" >/dev/null 2>&1 || true; }
cleanup
trap cleanup EXIT

step "building images"
# --format docker keeps the API image's HEALTHCHECK (see the Makefile).
podman build --format docker -t devtrack-api "$root/backend"
podman build -t devtrack-web "$root/frontend"

step "starting throwaway pod $pod on $base_url"
# Fresh random credentials each run; the database lives in RAM and dies
# with the pod, so nothing here is worth keeping secret for long.
db_password="$(openssl rand -hex 16)"
jwt_secret="$(openssl rand -hex 32)"

podman pod create --name "$pod" -p "127.0.0.1:$port:8080" >/dev/null
podman run -d --pod "$pod" --name "$pod-postgres" \
  -e POSTGRES_USER=devtrack -e POSTGRES_PASSWORD="$db_password" -e POSTGRES_DB=devtrack \
  --tmpfs /var/lib/postgresql/data \
  docker.io/library/postgres:17 >/dev/null
# The API retries the database on startup, so it can start alongside it.
# AUTH_RATE_LIMIT is raised because every test signs in from the same IP.
podman run -d --pod "$pod" --name "$pod-api" \
  -e DATABASE_URL="postgres://devtrack:$db_password@127.0.0.1:5432/devtrack?sslmode=disable" \
  -e JWT_SECRET="$jwt_secret" \
  -e AUTH_RATE_LIMIT=200 \
  localhost/devtrack-api:latest >/dev/null
podman run -d --pod "$pod" --name "$pod-web" localhost/devtrack-web:latest >/dev/null

step "waiting for the app to be ready"
for i in $(seq 1 60); do
  if curl -fsS "$base_url/ready" >/dev/null 2>&1; then break; fi
  if [[ $i -eq 60 ]]; then
    echo "The app did not become ready in 60s."
    podman logs --tail 50 "$pod-api"
    podman logs --tail 20 "$pod-web"
    exit 1
  fi
  sleep 1
done

step "playwright"
cd "$root/frontend"
[[ -d node_modules ]] || npm ci --silent
# Downloads Chromium only if this Playwright version doesn't have it yet.
# On CI machines also install the system libraries it needs.
if [[ -n "${CI:-}" ]]; then
  npx playwright install --with-deps chromium
else
  npx playwright install chromium
fi
if ! E2E_BASE_URL="$base_url" npx playwright test "$@"; then
  printf '\n==> API logs (last 50 lines)\n'
  podman logs --tail 50 "$pod-api"
  exit 1
fi
