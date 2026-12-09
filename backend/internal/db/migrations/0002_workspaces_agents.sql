-- 0002: upgrade the original schema (0001) for the net/http backend.
--
-- Adds workspaces (tenancy), agent principals, the agent job queue and
-- idempotency keys, and tightens existing tables with the constraints the
-- API relies on. Existing rows are kept: every existing user gets a personal
-- workspace and their projects move into it.
--
-- Runs in one transaction (see migrate.go): if any statement fails, nothing
-- is changed.

------------------------------------------------------------------------
-- users: humans (email + password) and agents (API key) in one table
------------------------------------------------------------------------
ALTER TABLE users
    ADD COLUMN kind TEXT NOT NULL DEFAULT 'human' CHECK (kind IN ('human', 'agent')),
    ADD COLUMN api_key_hash BYTEA UNIQUE,
    ADD COLUMN created_by UUID REFERENCES users (id) ON DELETE CASCADE,
    ALTER COLUMN email DROP NOT NULL,
    ALTER COLUMN password_hash DROP NOT NULL;

-- The global role column is replaced by per-workspace roles
-- (workspace_members.role), which Cedar evaluates.
ALTER TABLE users DROP COLUMN role;

ALTER TABLE users
    ADD CONSTRAINT users_full_name_not_blank CHECK (length(trim(full_name)) > 0),
    ADD CONSTRAINT users_credentials_by_kind CHECK (
        (kind = 'human' AND email IS NOT NULL AND password_hash IS NOT NULL AND api_key_hash IS NULL)
     OR (kind = 'agent' AND email IS NULL AND password_hash IS NULL AND api_key_hash IS NOT NULL)
    );

------------------------------------------------------------------------
-- workspaces: the tenancy boundary (personal or team)
------------------------------------------------------------------------
CREATE TABLE workspaces (
    id         UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    slug       TEXT NOT NULL UNIQUE CHECK (slug ~ '^[a-z0-9][a-z0-9-]{1,38}[a-z0-9]$'),
    name       TEXT NOT NULL CHECK (length(name) BETWEEN 1 AND 100),
    kind       TEXT NOT NULL CHECK (kind IN ('personal', 'team')),
    owner_id   UUID NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX workspaces_one_personal_per_user ON workspaces (owner_id) WHERE kind = 'personal';

CREATE TABLE workspace_members (
    workspace_id UUID NOT NULL REFERENCES workspaces (id) ON DELETE CASCADE,
    user_id      UUID NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    role         TEXT NOT NULL CHECK (role IN ('owner', 'admin', 'member', 'agent')),
    joined_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (workspace_id, user_id)
);
CREATE INDEX workspace_members_user ON workspace_members (user_id);

-- Backfill: a personal workspace per existing user, slug like "ada-1a2b3c".
INSERT INTO workspaces (slug, name, kind, owner_id)
SELECT
    COALESCE(NULLIF(trim(BOTH '-' FROM left(trim(BOTH '-' FROM
        regexp_replace(lower(split_part(email, '@', 1)), '[^a-z0-9]+', '-', 'g')), 30)), ''), 'user')
        || '-' || left(replace(id::text, '-', ''), 6),
    left(full_name, 88) || '''s workspace',
    'personal',
    id
FROM users;

INSERT INTO workspace_members (workspace_id, user_id, role)
SELECT id, owner_id, 'owner' FROM workspaces;

------------------------------------------------------------------------
-- projects: now belong to a workspace; key is unique per workspace
------------------------------------------------------------------------
ALTER TABLE projects
    ADD COLUMN workspace_id UUID REFERENCES workspaces (id) ON DELETE CASCADE,
    ADD COLUMN next_task_number INT NOT NULL DEFAULT 1;

UPDATE projects p SET workspace_id = w.id
FROM workspaces w
WHERE w.owner_id = p.owner_id AND w.kind = 'personal';

UPDATE projects p SET next_task_number = COALESCE(
    (SELECT max(t.task_number) + 1 FROM tasks t WHERE t.project_id = p.id), 1);

UPDATE projects SET key = upper(key);
UPDATE projects SET description = '' WHERE description IS NULL;

ALTER TABLE projects
    ALTER COLUMN workspace_id SET NOT NULL,
    ALTER COLUMN description SET DEFAULT '',
    ALTER COLUMN description SET NOT NULL,
    DROP CONSTRAINT projects_key_key,
    ADD CONSTRAINT projects_workspace_id_key_key UNIQUE (workspace_id, key),
    ADD CONSTRAINT projects_key_format CHECK (key ~ '^[A-Z][A-Z0-9]{1,9}$'),
    ADD CONSTRAINT projects_name_not_blank CHECK (length(trim(name)) > 0);

CREATE INDEX projects_workspace ON projects (workspace_id);

-- Per-project membership is replaced by workspace membership.
INSERT INTO workspace_members (workspace_id, user_id, role)
SELECT p.workspace_id, pm.user_id, 'member'
FROM project_members pm
JOIN projects p ON p.id = pm.project_id
ON CONFLICT DO NOTHING;

DROP TABLE project_members;

------------------------------------------------------------------------
-- tasks: kanban cards with flags and optimistic-concurrency versions
------------------------------------------------------------------------
UPDATE tasks SET status = upper(replace(status, ' ', '_'));
UPDATE tasks SET status = 'TODO' WHERE status NOT IN ('TODO', 'IN_PROGRESS', 'IN_REVIEW', 'DONE');
UPDATE tasks SET priority = upper(priority);
UPDATE tasks SET priority = 'MEDIUM' WHERE priority NOT IN ('LOW', 'MEDIUM', 'HIGH', 'URGENT');
UPDATE tasks SET description = '' WHERE description IS NULL;

ALTER TABLE tasks
    ADD COLUMN flags TEXT[] NOT NULL DEFAULT '{}',
    ADD COLUMN version INT NOT NULL DEFAULT 1,
    ALTER COLUMN description SET DEFAULT '',
    ALTER COLUMN description SET NOT NULL,
    ADD CONSTRAINT tasks_status_valid CHECK (status IN ('TODO', 'IN_PROGRESS', 'IN_REVIEW', 'DONE')),
    ADD CONSTRAINT tasks_priority_valid CHECK (priority IN ('LOW', 'MEDIUM', 'HIGH', 'URGENT')),
    ADD CONSTRAINT tasks_title_not_blank CHECK (length(trim(title)) > 0),
    -- Lets child tables use composite FKs that pin rows to one project.
    ADD CONSTRAINT tasks_project_id_id_key UNIQUE (project_id, id);

-- Board query: one column of one project, in card order. Replaces the
-- (project_id, status) index, which is a prefix of this one.
DROP INDEX idx_tasks_project_status;
CREATE INDEX tasks_board ON tasks (project_id, status, position);

------------------------------------------------------------------------
-- task_dependencies: DAG edges, predecessor must be DONE before successor
------------------------------------------------------------------------
-- Remove edges the new constraints would reject (none expected).
DELETE FROM task_dependencies WHERE predecessor_id = successor_id;
DELETE FROM task_dependencies d
USING tasks a, tasks b
WHERE a.id = d.predecessor_id AND b.id = d.successor_id
  AND (a.project_id <> d.project_id OR b.project_id <> d.project_id);

ALTER TABLE task_dependencies
    ADD CONSTRAINT task_dependencies_no_self_loop CHECK (predecessor_id <> successor_id),
    -- Cross-project edges become impossible at the database level.
    ADD CONSTRAINT task_dependencies_predecessor_same_project
        FOREIGN KEY (project_id, predecessor_id) REFERENCES tasks (project_id, id) ON DELETE CASCADE,
    ADD CONSTRAINT task_dependencies_successor_same_project
        FOREIGN KEY (project_id, successor_id) REFERENCES tasks (project_id, id) ON DELETE CASCADE;

CREATE INDEX task_dependencies_successor ON task_dependencies (successor_id);

------------------------------------------------------------------------
-- agent_jobs: work handed to an agent, reviewed by a human
------------------------------------------------------------------------
-- Lifecycle: queued -> running -> awaiting_review -> approved | rejected,
-- request-changes sends it back to queued. Running jobs hold a lease; an
-- expired lease is requeued, or failed once max_attempts is reached.
CREATE TABLE agent_jobs (
    id               UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id       UUID NOT NULL,
    task_id          UUID NOT NULL,
    agent_id         UUID NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    requested_by     UUID NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    rules            TEXT NOT NULL DEFAULT '',
    status           TEXT NOT NULL DEFAULT 'queued'
                     CHECK (status IN ('queued', 'running', 'awaiting_review', 'approved', 'rejected', 'failed', 'cancelled')),
    result           TEXT,
    review_note      TEXT,
    attempts         INT NOT NULL DEFAULT 0,
    max_attempts     INT NOT NULL DEFAULT 3 CHECK (max_attempts BETWEEN 1 AND 10),
    lease_expires_at TIMESTAMPTZ,
    created_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    FOREIGN KEY (project_id, task_id) REFERENCES tasks (project_id, id) ON DELETE CASCADE
);
-- At most one open job per task, enforced by the database.
CREATE UNIQUE INDEX agent_jobs_one_open_per_task ON agent_jobs (task_id)
    WHERE status IN ('queued', 'running', 'awaiting_review');
CREATE INDEX agent_jobs_queue ON agent_jobs (agent_id, created_at) WHERE status = 'queued';
CREATE INDEX agent_jobs_leases ON agent_jobs (lease_expires_at) WHERE status = 'running';
CREATE INDEX agent_jobs_project ON agent_jobs (project_id, created_at DESC);

------------------------------------------------------------------------
-- idempotency_keys: safe retries for POST requests
------------------------------------------------------------------------
CREATE TABLE idempotency_keys (
    principal_id  UUID NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    key           TEXT NOT NULL,
    request_hash  BYTEA NOT NULL,
    status_code   INT,
    response_body BYTEA,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    completed_at  TIMESTAMPTZ,
    PRIMARY KEY (principal_id, key)
);
CREATE INDEX idempotency_keys_created ON idempotency_keys (created_at);
