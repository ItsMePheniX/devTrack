-- name: CreateProject :one
INSERT INTO projects (workspace_id, key, name, description, owner_id)
VALUES ($1, $2, $3, $4, $5)
RETURNING *;

-- name: GetProject :one
SELECT * FROM projects WHERE id = $1;

-- name: ListProjects :many
SELECT * FROM projects WHERE workspace_id = $1 ORDER BY created_at;

-- name: UpdateProject :one
UPDATE projects
SET name = @name, description = @description, updated_at = now()
WHERE id = @id
RETURNING *;

-- name: DeleteProject :execrows
DELETE FROM projects WHERE id = $1;

-- name: LockProject :exec
-- Row lock that serialises DAG edits within one project.
SELECT id FROM projects WHERE id = $1 FOR UPDATE;

-- name: NextTaskNumber :one
-- Atomically reserves the next task number (and row-locks the project).
UPDATE projects
SET next_task_number = next_task_number + 1
WHERE id = $1
RETURNING (next_task_number - 1)::int AS number;
