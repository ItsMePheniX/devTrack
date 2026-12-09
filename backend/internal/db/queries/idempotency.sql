-- name: ReserveIdempotencyKey :execrows
-- 1 row = we own the key; 0 rows = it already exists.
INSERT INTO idempotency_keys (principal_id, key, request_hash)
VALUES ($1, $2, $3)
ON CONFLICT DO NOTHING;

-- name: GetIdempotencyKey :one
SELECT * FROM idempotency_keys WHERE principal_id = $1 AND key = $2;

-- name: CompleteIdempotencyKey :exec
UPDATE idempotency_keys
SET status_code = $3, response_body = $4, completed_at = now()
WHERE principal_id = $1 AND key = $2;

-- name: ReleaseIdempotencyKey :exec
DELETE FROM idempotency_keys WHERE principal_id = $1 AND key = $2;

-- name: DeleteExpiredIdempotencyKeys :execrows
DELETE FROM idempotency_keys WHERE created_at < now() - make_interval(hours => 24);
