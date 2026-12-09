-- Naming: predecessor must be DONE before successor can start
-- (the API calls the predecessor a "blocker").

-- name: AddDependency :exec
INSERT INTO task_dependencies (project_id, predecessor_id, successor_id)
VALUES ($1, $2, $3);

-- name: RemoveDependency :execrows
DELETE FROM task_dependencies WHERE predecessor_id = $1 AND successor_id = $2;

-- name: PathExists :one
-- Is there a path from_id -> ... -> to_id? Walks only the reachable part of
-- the graph; UNION (not UNION ALL) de-duplicates, so it always terminates.
WITH RECURSIVE reach AS (
    SELECT d.successor_id AS id FROM task_dependencies d WHERE d.predecessor_id = @from_id
    UNION
    SELECT d.successor_id AS id FROM task_dependencies d JOIN reach r ON d.predecessor_id = r.id
)
SELECT EXISTS (SELECT 1 FROM reach r WHERE r.id = @to_id::uuid) AS found;

-- name: ListProjectDependencies :many
SELECT predecessor_id, successor_id FROM task_dependencies WHERE project_id = $1;

-- name: ListPredecessors :many
SELECT predecessor_id FROM task_dependencies WHERE successor_id = $1;
