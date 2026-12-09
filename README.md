# devTrack

A keyboard-first project tracker for developers, where tasks can be handed to
AI agents and come back for human review.

- **Workspaces and projects**: personal and team workspaces, members and roles.
- **Kanban board** with drag-and-drop and keyboard moves.
- **Task graph**: dependencies between tasks are a DAG (cycles are refused);
  the server computes the order and which tasks are ready to start.
- **Agent hand-off**: give a task to an agent with rules; the agent claims the
  job through the API, reports a result, and a human approves, rejects or
  requests changes.

## Stack

| Part | What |
|---|---|
| `backend/` | Go standard library `net/http` API, PostgreSQL via sqlc, Cedar policies for access control |
| `frontend/` | Vite + React + TypeScript, TanStack Router/Query, shadcn/ui, served by Caddy |
| `deploy/` | Kubernetes YAML for a Podman pod (Postgres, API, web) |
| `bruno_api_collection/` | Bruno requests covering every endpoint, in run order |
| `docs/` | Frontend design spec and implementation plan |

## Run

devTrack runs as a Podman pod. Once, create `deploy/secrets.yaml` from
`deploy/secrets.example.yaml` and load it:

```bash
make secrets
```

Then build the images and start the pod:

```bash
make up
```

The app is at http://localhost:8080. `make down` stops it (the database volume
is kept); `make logs` and `make status` show what it is doing. `make help`
lists every target.

For frontend work, `npm --prefix frontend run dev` serves the UI with hot
reload on http://localhost:5173 and proxies `/api` to the pod.

## Test

```bash
make ci      # gofmt, go vet, sqlc diff, build, backend tests, frontend build and unit tests
make test    # backend tests only, against a throwaway Podman Postgres
make e2e     # build both images, run them in a throwaway pod, drive the app with Playwright
```

`make e2e` uses its own pod (`devtrack-e2e`, on 127.0.0.1:18080, database in
RAM), so it runs fine while the `make up` pod is running and never touches its
data. GitHub Actions runs `make ci` and then `make e2e` on every push and pull
request.

## More

- [Backend: API reference, migrations, layout](backend/README.md)
- [Frontend design](docs/specs/2026-12-08-frontend-design.md)
- Early design diagrams: [requirements (FRs and NFRs)](docs/diagrams/requirements.png),
  [high-level design](docs/diagrams/hld.png)
