# devTrack frontend design

Date: 2026-12-08
Status: approved

## Goal

A keyboard-first web app for developers on top of the existing Go `net/http` API.
It covers the FRs that need a UI: registration and login, personal and team
workspaces, the kanban board, the task DAG, and handing tasks to agents with a
human review step.

"Suited for developers" means:

- Every action is reachable from the keyboard and from a command palette (Cmd+K).
- Dense, dark-first UI with monospace task keys (`API-12`).
- The graph and the agent review queue are first-class screens, not hidden extras.

Claude writes the frontend code; the user reviews it and reads React/TypeScript.

## Decision

Vite + React + TypeScript single-page app, served as static files.

Rejected:

- Server-rendered React (Next.js, TanStack Start): adds a Node server to the pod
  for no gain. The API already does auth with bearer tokens and there is no SEO need.
- Go templates + htmx: drag-and-drop kanban, an interactive graph, a command
  palette and optimistic updates would all be hand-built, and HTML rendering would
  be mixed into an API that agents use as plain JSON.

## Screens

All screens share one shell: top bar (breadcrumb, Cmd+K search), left sidebar
(Board, Graph, Reviews, Agents, project list), and a footer strip of shortcut hints.

| Screen | Route | Data |
|---|---|---|
| Login / register | `/login`, `/register` | `POST /auth/login`, `POST /auth/register` |
| Workspace home | `/w/$slug` | `GET /workspaces/{slug}`, `GET /workspaces/{slug}/projects` |
| Board | `/w/$slug/p/$projectId/board` | `GET /projects/{id}/board` + `GET /projects/{id}/graph` (ready set) |
| Graph | `/w/$slug/p/$projectId/graph` | `GET /projects/{id}/graph` |
| Reviews | `/w/$slug/reviews` | `GET /projects/{id}/agent-jobs?status=awaiting_review` per project |
| Agents | `/w/$slug/agents` | `GET /workspaces/{slug}/members` filtered to `kind=agent`; create, rotate key |
| Task detail | drawer over the board, `?task=$taskId` | `GET /tasks/{id}`, comments, dependencies |

### Board

- Four columns from the task status enum: `TODO`, `IN_PROGRESS`, `IN_REVIEW`, `DONE`.
- Each card shows the key, title, priority and flags, plus one state tag:
  "ready" (in the graph's ready set), "blocked by X" (non-empty `blocked_by`),
  "agent working" (open job), or "needs your review" (job `awaiting_review`).
- Moving a card (mouse drag, or `shift+left/right` on the focused card) sends
  `PATCH /tasks/{id}` with `status`, `position` and `version`.
- An agent drop zone below the columns. Dropping a card there, or pressing `a`,
  opens the handoff form: pick an agent, write rules, set max attempts (1 to 10),
  then `POST /tasks/{id}/agent-jobs`.

### Graph

- Nodes are placed in columns by the topological levels the server returns.
  No layout library is used; graph computation stays on the server.
- Ready tasks and tasks with an open agent job are colored; others are neutral.
- Dragging from one node to another calls `POST /tasks/{id}/dependencies`. A cycle
  is rejected by the server and shown as a toast. Selecting an edge and pressing
  `backspace` removes it.

### Reviews

- Left: list of jobs awaiting review. Right: the task, the job's rules, the agent's
  `result`, and a note field.
- `a` approve, `r` request changes, `x` reject, each calling
  `POST /agent-jobs/{id}/review`. `j`/`k` move through the list.

### Command palette and shortcuts

- `cmdk` palette lists every action in the app, grouped into Actions and Go to.
  Actions are context-aware (they target the focused task when there is one).
- Global shortcuts: `c` new task, `g b` board, `g g` graph, `g r` reviews,
  `g p` switch project, `j`/`k` move focus, `enter` open task, `?` shortcut sheet.
- Shortcuts are defined once in a registry; the palette, the `?` sheet and the
  footer hints all read from it, so they can't drift apart.
- Shortcuts are ignored while focus is in a text field.

## Structure

```
frontend/
  src/
    api/          client.ts, types.ts, one module per resource (auth, workspaces,
                  projects, tasks, jobs, comments)
    routes/       TanStack Router file routes
    features/
      board/      columns, card, drag handling, handoff form
      graph/      level layout, node and edge components
      reviews/    inbox list, review panel
      palette/    command palette
      shortcuts/  registry, key listener, `?` sheet
      auth/       login and register forms, token storage
    ui/           hand-written components (Tailwind, native <dialog>)
    main.tsx
  e2e/            Playwright tests
```

Rules:

- Only `api/` calls `fetch`. Features use query hooks built on `api/`.
- A feature folder does not import from another feature folder; shared pieces go
  in `ui/` or `api/`.
- `api/types.ts` mirrors `backend/internal/handlers/dto.go` by hand. When a DTO
  changes, this file changes in the same commit.

## Data flow

### API client

- Base path `/api/v1`. The value of `VITE_API_URL` is used when set; otherwise
  same-origin.
- Adds `Authorization: Bearer <token>` when a token is stored.
- For create endpoints marked (I), adds an `Idempotency-Key` header. The key is
  generated once per form submit and reused on retries of that submit.
- Non-2xx responses are parsed into `ApiError { status, code, message, fields }`,
  matching `httpx.Error`.

### Auth

- Login returns a JWT, stored in `localStorage` (v1 trade-off; see out of scope).
- On app start, `GET /me` loads the user and their workspaces. Failure with 401
  clears the token and redirects to `/login`.
- Any 401 from any request does the same.

### Server state

TanStack Query owns all server data. Query keys:

- `['me']`, `['workspace', slug]`, `['projects', slug]`, `['members', slug]`
- `['board', projectId]`, `['graph', projectId]`
- `['task', taskId]`, `['comments', taskId]`
- `['jobs', projectId, status]`, `['job', jobId]`

After a mutation, the affected keys are invalidated: a task move invalidates
`board` and `graph`; a dependency change invalidates `graph` and `board`; a review
invalidates `jobs` and `board`.

### Optimistic moves and conflicts

1. On drop, the board cache is updated immediately.
2. `PATCH /tasks/{id}` is sent with the task's current `version`.
3. On success, the returned task replaces the cached one.
4. On 409, the cache is rolled back, `board` is refetched, and a toast says the task
   was changed by someone else.

### Agent job freshness

There is no server push yet. Job queries poll every 5 seconds while any job in view
is `queued` or `running`, and stop polling otherwise. The reviews inbox (and the
sidebar badge) refetches its `awaiting_review` lists every 15 seconds.

### Local development

Vite's dev server proxies `/api` to `DEVTRACK_API_URL` (default `http://localhost:8080`,
the Podman pod; `http://localhost:8000` for `go run`), so the browser makes
same-origin requests and the backend's CORS list doesn't need the dev origin.

## Error handling

| Case | Behavior |
|---|---|
| 422 `validation_failed` | Each entry in `fields` shown under its form field |
| 401 | Clear token, redirect to `/login`, keep the intended URL to return to |
| 403 `forbidden` | Toast: "You can't do this in this workspace." |
| 404 | Route-level "not found" view |
| 409 on task update | Roll back, refetch, toast (see above) |
| 409 on dependency (cycle) | Toast with the server's message |
| 429 / 503 (load shedding) | Toast, TanStack Query retries reads with backoff |
| Network failure | Toast with a retry action |
| Anything else | Route error boundary with the request ID if present |

Mutations are not retried automatically except creates, which are safe because of
the idempotency key.

## Testing

- **Unit (Vitest + React Testing Library):** API client (headers, error parsing,
  idempotency key reuse), board merge of board + graph data into card tags,
  optimistic move and rollback, shortcut registry (no handling inside inputs,
  `g` sequences).
- **End to end (Playwright):** against the real API running in Podman. One flow:
  register, create a project, create two tasks with a dependency, move a card,
  hand a task to an agent, simulate the agent with its API key (claim, result),
  approve the job in Reviews.
- `scripts/ci.sh` gains a frontend step: typecheck and unit tests. There is no
  separate linter; `tsc` runs in strict mode with unused-code checks.

## Dependencies (approved 2026-12-08, revised in the implementation plan)

Runtime: `react`, `react-dom`, `@tanstack/react-router`, `@tanstack/react-query`,
`@dnd-kit/react`, `@xyflow/react`, `cmdk`, `sonner`.

Build and dev: `vite`, `@vitejs/plugin-react`, `typescript`, `@types/react`,
`@types/react-dom`, `tailwindcss`, `@tailwindcss/vite`, `vitest`, `jsdom`,
`@testing-library/react`, `@testing-library/dom`, `@playwright/test`.

Changes from the first list: `@dnd-kit/helpers` and shadcn/ui (with its Radix,
`clsx`, `tailwind-merge` and `class-variance-authority` dependencies) are dropped;
UI components are hand-written instead. The six added dev packages are the
tooling the approved ones need (React and Tailwind Vite plugins, React types, a
DOM for Vitest, and the Testing Library peer dependency). Routing is code-based,
so the TanStack Router codegen plugin isn't needed.

Adding any package not on this list needs the user's approval first.

## Deployment

After the app works locally: a third container in the Podman pod
(`deploy/devtrack.yaml`). A multi-stage `frontend/Containerfile` builds the static
files and serves them with Caddy, which also forwards `/api`, `/health` and
`/ready` to the API on `localhost:8000` inside the pod. Caddy takes over host
port 8080 from the API, so `http://localhost:8080/api/...` keeps working; the API
port is no longer published directly. Postgres stays on 5433 for local tools.

## Out of scope for v1

- Server push (SSE) for job and board updates; polling covers it.
- httpOnly cookie auth instead of `localStorage` (needs a backend change).
- Generating `types.ts` from an OpenAPI spec.
- A single cross-project reviews endpoint (v1 calls one per project).
- CLI, editor integration.
- Syncing with external workspace, kanban or scrum tools (long-term FR).
