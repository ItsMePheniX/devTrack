-- name: CreateJob :one
INSERT INTO agent_jobs (project_id, task_id, agent_id, requested_by, rules, max_attempts)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING *;

-- name: GetJob :one
SELECT * FROM agent_jobs WHERE id = $1;

-- name: GetJobForUpdate :one
SELECT * FROM agent_jobs WHERE id = $1 FOR UPDATE;

-- name: ListJobsByProject :many
SELECT * FROM agent_jobs
WHERE project_id = @project_id
  AND (sqlc.narg(status)::text IS NULL OR status = sqlc.narg(status)::text)
ORDER BY created_at DESC
LIMIT 100;

-- name: CountJobsForAgent :one
SELECT count(*) FROM agent_jobs WHERE agent_id = $1 AND status = $2;

-- name: ClaimNextJob :one
-- SKIP LOCKED lets several workers for the same agent claim concurrently
-- without blocking each other or double-claiming a job.
UPDATE agent_jobs
SET status = 'running', attempts = attempts + 1,
    lease_expires_at = now() + make_interval(secs => @lease_seconds::float8),
    updated_at = now()
WHERE id = (
    SELECT q.id FROM agent_jobs q
    WHERE q.agent_id = @agent_id AND q.status = 'queued'
    ORDER BY q.created_at
    FOR UPDATE SKIP LOCKED
    LIMIT 1
)
RETURNING *;

-- name: ExtendLease :one
UPDATE agent_jobs
SET lease_expires_at = now() + make_interval(secs => @lease_seconds::float8), updated_at = now()
WHERE id = @id AND agent_id = @agent_id AND status = 'running'
RETURNING *;

-- name: FinishJob :one
-- Moves a running job owned by the agent to its next state.
UPDATE agent_jobs
SET status = @status, result = @result, lease_expires_at = NULL, updated_at = now()
WHERE id = @id AND agent_id = @agent_id AND status = 'running'
RETURNING *;

-- name: SetJobStatus :one
UPDATE agent_jobs
SET status = @status, review_note = @review_note, lease_expires_at = NULL, updated_at = now()
WHERE id = @id
RETURNING *;

-- name: ReapExpiredLeases :many
-- Crashed or stalled agents: requeue, or fail once attempts are used up.
UPDATE agent_jobs
SET status = CASE WHEN attempts >= max_attempts THEN 'failed' ELSE 'queued' END,
    result = CASE WHEN attempts >= max_attempts THEN 'lease expired; max attempts reached' ELSE result END,
    lease_expires_at = NULL,
    updated_at = now()
WHERE status = 'running' AND lease_expires_at < now()
RETURNING id, task_id, status;
