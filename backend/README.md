# devTrack backend

Go standard library `net/http` API backed by PostgreSQL.

## Run

devTrack runs only as a Podman pod (see `deploy/` and the root `Makefile`):

```bash
make secrets && make up      # from the repo root: pod with Postgres, API and web
```

- App and API: http://localhost:8080 (`/api/v1/...`)
- Postgres: `127.0.0.1:5433`, database/user `devtrack`, password from
  `deploy/secrets.yaml` (for pgAdmin)

After changing backend code, `make up` rebuilds the image and replaces the pod.
Configuration comes from environment variables set in `deploy/devtrack.yaml`
and the secret in `deploy/secrets.yaml`; `.env.example` lists every variable
with its default.

Migrations in `internal/db/migrations` run automatically on startup and are
recorded in `schema_migrations`:

- `0001_init.sql` is the original schema from the Gin version, unchanged. It uses
  `IF NOT EXISTS`, so on a database that already has it, it changes nothing.
- `0002_workspaces_agents.sql` upgrades it in place, keeping existing rows: every
  user gets a personal workspace, projects move into it, `project_members` becomes
  `workspace_members`, and the agent job queue and idempotency tables are added.

Each migration runs in one transaction, so a failure leaves the database as it was.

## Test

```bash
make test                               # from the repo root: all tests
make test ARGS="-run TestAuthFlow -v"   # one test, verbose
make ci                                 # format, vet, sqlc, build, then all tests
```

Tests always run against a throwaway Postgres container (Podman, RAM disk,
removed afterwards), never against a database on your machine. Plain
`go test ./...` runs only the unit tests; the database tests skip themselves.

GitHub Actions (`.github/workflows/ci.yml`) runs the same `make ci`, then
`make e2e` (both images in a throwaway pod, driven by Playwright), on every
push and pull request, on an ubuntu-24.04 runner (Podman and Node.js are
preinstalled there).

## Regenerate the data layer

After editing `internal/db/queries/*.sql` or a migration:

```bash
sqlc generate
```

## Layout

| Path | What it does |
|---|---|
| `cmd/api` | Entry point: config, DB connect with retry, migrations, server, graceful shutdown |
| `internal/config` | 12-factor config from environment variables |
| `internal/db` | SQL migrations, sqlc queries, generated code, migration runner |
| `internal/auth` | bcrypt, JWT (humans), API keys (agents), Cedar policies + authorizer |
| `internal/middleware` | Request ID, logging, panic recovery, CORS, load shedding, authentication, idempotency |
| `internal/httpx` | JSON read/write, typed API errors, validation |
| `internal/dag` | Topological order, parallel "waves" and ready set for the task graph |
| `internal/handlers` | HTTP handlers and route table (`routes.go`) |

## API

All endpoints except auth and probes need `Authorization: Bearer <token>`:
an access token (JWT) for humans, or an `dta_...` API key for agents.

Human sessions: register and login return a short-lived access token
(`JWT_TTL`, default 15 min) in the JSON body and set a refresh token in the
`devtrack_refresh` cookie (httpOnly, SameSite=Strict, path `/api/v1/auth`).
When the access token expires, `POST /api/v1/auth/refresh` returns a new one
and replaces the refresh token. Presenting a replaced refresh token again
(after a 10 s grace period for parallel tabs) is treated as theft and ends
the session. Every access token names its session, and each request checks
the session is still active, so logout takes effect immediately.
POST endpoints marked (I) accept an `Idempotency-Key` header.

Sign-in endpoints are rate-limited (`internal/middleware/ratelimit.go`):
register, login, refresh and the OAuth routes allow `AUTH_RATE_LIMIT`
requests per minute per client IP (default 20), and login allows
`LOGIN_FAILURE_LIMIT` failed attempts per 15 minutes per email, from any IP
(default 10; successful logins don't count). Past either limit the API answers
429 with code `rate_limited` and a `Retry-After` header. The client IP is the
last `X-Forwarded-For` entry when the request comes from the local proxy
(Caddy), otherwise the peer address. Counters live in memory, so they reset
when the API restarts and apply per API process.

Sign in with Google or GitHub (on when `GOOGLE_*` / `GITHUB_*` client
credentials and `PUBLIC_URL` are set; see `.env.example`): the browser opens
`/api/v1/auth/oauth/{provider}/start`, the provider sends it back to
`.../callback`, which starts a session (refresh cookie only) and redirects to
the SPA's `/auth/callback`, which calls `/auth/refresh` for the access
token. A provider login links to the existing account with the same email
only when the provider reports that email as verified; unverified emails
are refused. Failures redirect to `/login?oauth_error=<code>`.

| Method and path | Who | Purpose |
|---|---|---|
| `GET /health`, `GET /ready` | anyone | liveness / readiness (DB ping) |
| `POST /api/v1/auth/register`, `/login` | anyone | create account (+ personal workspace) / log in |
| `POST /api/v1/auth/refresh` | refresh cookie | new access token, rotates the refresh cookie |
| `POST /api/v1/auth/logout` | anyone | end this session (cookie and/or bearer); always 204 |
| `POST /api/v1/auth/logout-all` | human | end all of the caller's sessions |
| `GET /api/v1/auth/providers` | anyone | configured sign-in providers (`google`, `github`) |
| `GET /api/v1/auth/oauth/{provider}/start`, `.../callback` | browser | Google/GitHub sign-in redirects |
| `GET /api/v1/me` | any | caller and their workspaces |
| `GET, POST (I) /api/v1/workspaces` | human | list / create team workspace |
| `GET /api/v1/workspaces/{slug}` and `/members` | member | workspace details / members |
| `POST /api/v1/workspaces/{slug}/members`, `DELETE .../members/{userID}` | admin | add or remove members |
| `POST (I) /api/v1/workspaces/{slug}/agents`, `POST .../agents/{id}/rotate-key` | admin | create agent (returns key once) / rotate key |
| `GET, POST (I) /api/v1/workspaces/{slug}/projects` | member | list / create projects |
| `GET, PATCH, DELETE /api/v1/projects/{id}` | member (delete: admin) | project CRUD |
| `GET /api/v1/projects/{id}/board` | member, agent | kanban columns |
| `GET /api/v1/projects/{id}/graph` | member, agent | DAG: topological order, levels, ready tasks |
| `POST (I) /api/v1/projects/{id}/tasks` | member | create task (optional `blocked_by`) |
| `GET, PATCH, DELETE /api/v1/tasks/{id}` | member | task CRUD and kanban moves (PATCH needs `version`) |
| `GET, POST (I) /api/v1/tasks/{id}/comments` | member, agent | list / add comments |
| `POST /api/v1/tasks/{id}/dependencies`, `DELETE .../dependencies/{blockerID}` | member | add (cycle-checked) / remove blocker |
| `POST (I) /api/v1/tasks/{id}/agent-jobs` | member | hand a task to an agent, with rules |
| `GET /api/v1/projects/{id}/agent-jobs?status=`, `GET /api/v1/agent-jobs/{id}` | member, agent (own jobs) | list / get jobs |
| `POST /api/v1/agent-jobs/{id}/review` | member | `approve`, `reject` or `request_changes` |
| `POST /api/v1/agent-jobs/{id}/cancel` | member | cancel an open job |
| `POST /api/v1/agent/jobs/claim` | agent | lease oldest queued job (204 if none) |
| `POST /api/v1/agent/jobs/{id}/heartbeat` | agent | extend lease |
| `POST /api/v1/agent/jobs/{id}/result` | agent | report `success` (to review) or `failure` (retry) |

Task `status` is `TODO`, `IN_PROGRESS`, `IN_REVIEW` or `DONE`; `priority` is
`LOW`, `MEDIUM`, `HIGH` or `URGENT` (matching the original schema). Register takes
`email`, `password` and `full_name`.

Errors use one shape: `{"error": {"code": "...", "message": "...", "fields": {...}}}`.
