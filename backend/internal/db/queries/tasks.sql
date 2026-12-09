-- name: CreateTask :one
INSERT INTO tasks (project_id, task_number, title, description, status, priority, position, flags,
                   assignee_id, reporter_id, estimated_hours, due_date)
VALUES (
    @project_id, @task_number, @title, @description, @status::text, @priority,
    (SELECT COALESCE(MAX(t.position), 0) + 1024 FROM tasks t WHERE t.project_id = @project_id AND t.status = @status::text)::float8,
    @flags::text[], @assignee_id, @reporter_id, @estimated_hours, @due_date
)
RETURNING *;

-- name: GetTask :one
SELECT * FROM tasks WHERE id = $1;

-- name: GetTaskForUpdate :one
SELECT * FROM tasks WHERE id = $1 FOR UPDATE;

-- name: ListTasksByProject :many
SELECT * FROM tasks WHERE project_id = $1 ORDER BY status, position;

-- name: UpdateTask :one
-- Optimistic concurrency: no row is returned if version changed meanwhile.
UPDATE tasks
SET title = @title, description = @description, status = @status, priority = @priority,
    position = @position, flags = @flags::text[], assignee_id = @assignee_id,
    estimated_hours = @estimated_hours, actual_hours = @actual_hours, due_date = @due_date,
    version = version + 1, updated_at = now()
WHERE id = @id AND version = @version
RETURNING *;

-- name: SetTaskWorkflow :exec
-- Used by the agent job flow, which owns the task row lock.
UPDATE tasks
SET status = @status, assignee_id = @assignee_id, version = version + 1, updated_at = now()
WHERE id = @id;

-- name: DeleteTask :execrows
DELETE FROM tasks WHERE id = $1;

-- name: CountOpenBlockers :one
SELECT count(*) FROM task_dependencies d
JOIN tasks t ON t.id = d.predecessor_id
WHERE d.successor_id = $1 AND t.status <> 'DONE';

-- name: NextPosition :one
-- Position for a card appended to the bottom of a kanban column.
SELECT (COALESCE(MAX(position), 0) + 1024)::float8 AS position
FROM tasks WHERE project_id = $1 AND status = $2;

-- name: CountAssignedTasks :many
-- Tasks assigned to the user, per workspace they still belong to and status.
SELECT p.workspace_id, t.status, count(*) AS n
FROM tasks t
JOIN projects p ON p.id = t.project_id
JOIN workspace_members m ON m.workspace_id = p.workspace_id AND m.user_id = @user_id
WHERE t.assignee_id = @user_id
GROUP BY p.workspace_id, t.status;
