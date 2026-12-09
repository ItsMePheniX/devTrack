-- name: CreateSession :one
INSERT INTO auth_sessions (user_id, refresh_hash, user_agent, expires_at)
VALUES (@user_id, @refresh_hash::bytea, @user_agent::text, @expires_at)
RETURNING *;

-- name: GetActiveSessionUser :one
-- Used on every authenticated request: the session must be live and the
-- user must still exist and be human.
SELECT u.id, u.kind
FROM auth_sessions s
JOIN users u ON u.id = s.user_id
WHERE s.id = @id AND s.user_id = @user_id
  AND s.revoked_at IS NULL AND s.expires_at > now()
  AND u.kind = 'human';

-- name: LockSessionByRefreshHash :one
-- Matches the current or the previous refresh token, and locks the row so
-- two refreshes of the same session run one after the other.
SELECT *, (refresh_hash = @hash::bytea)::boolean AS is_current
FROM auth_sessions
WHERE refresh_hash = @hash::bytea OR prev_refresh_hash = @hash::bytea
FOR UPDATE;

-- name: RotateSession :exec
UPDATE auth_sessions
SET prev_refresh_hash = refresh_hash, refresh_hash = @refresh_hash::bytea, rotated_at = now()
WHERE id = @id;

-- name: RevokeSession :execrows
UPDATE auth_sessions SET revoked_at = now()
WHERE id = @id AND revoked_at IS NULL;

-- name: RevokeSessionByRefreshHash :execrows
UPDATE auth_sessions SET revoked_at = now()
WHERE (refresh_hash = @hash::bytea OR prev_refresh_hash = @hash::bytea) AND revoked_at IS NULL;

-- name: RevokeUserSessions :execrows
UPDATE auth_sessions SET revoked_at = now()
WHERE user_id = @user_id AND revoked_at IS NULL;

-- name: DeleteDeadSessions :execrows
-- Housekeeping: sessions that expired or were revoked more than a day ago.
DELETE FROM auth_sessions
WHERE expires_at < now() - interval '1 day'
   OR revoked_at < now() - interval '1 day';

-- name: RevokeOtherUserSessions :execrows
-- After a password change: every other device has to log in again.
UPDATE auth_sessions SET revoked_at = now()
WHERE user_id = @user_id AND id <> @keep_id AND revoked_at IS NULL;

-- name: CountActiveSessions :one
SELECT count(*) FROM auth_sessions
WHERE user_id = @user_id AND revoked_at IS NULL AND expires_at > now();
