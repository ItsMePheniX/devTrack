-- name: CreateComment :one
INSERT INTO task_comments (task_id, user_id, content)
VALUES ($1, $2, $3)
RETURNING *;

-- name: ListComments :many
SELECT c.id, c.task_id, c.user_id, c.content, c.created_at, c.updated_at, u.full_name, u.kind
FROM task_comments c
JOIN users u ON u.id = c.user_id
WHERE c.task_id = $1
ORDER BY c.created_at;
