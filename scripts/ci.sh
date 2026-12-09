#!/usr/bin/env bash
# Local CI: the checks a CI server would run, in the same order.
#
#   ./scripts/ci.sh        (or: make ci)
#
# Tests always run against a throwaway Postgres in Podman (scripts/test.sh),
# never against a database on your machine.
set -euo pipefail

scripts_dir="$(cd "$(dirname "$0")" && pwd)"
cd "$scripts_dir/../backend"

step() { printf '\n==> %s\n' "$*"; }

step "gofmt: code is formatted"
unformatted=$(gofmt -l .)
if [[ -n "$unformatted" ]]; then
  echo "These files need 'gofmt -w':"; echo "$unformatted"; exit 1
fi

step "go vet: static checks"
go vet ./...

step "sqlc: generated code matches the SQL"
sqlc diff

step "go build: everything compiles"
go build ./...

step "tests: unit + end-to-end against throwaway Podman Postgres"
"$scripts_dir/test.sh"

step "frontend: typecheck, production build and unit tests"
(
  cd "$scripts_dir/../frontend"
  npm ci --silent
  npm run build      # tsc --noEmit, then vite build: catches bundling errors typecheck misses
  npx vitest run
)

step "all checks passed"
