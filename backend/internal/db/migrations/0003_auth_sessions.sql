-- Login sessions for humans: one row per login (per browser/device).
--
-- Access tokens (short-lived JWTs) carry the session id, and every request
-- checks the session is still active, so logging out takes effect at once.
-- The refresh token is a random secret stored only as its SHA-256 hash; it
-- rotates on every use. prev_refresh_hash keeps the token it replaced, so a
-- second use of an old token (a sign it was stolen) can be detected and the
-- whole session revoked.
CREATE TABLE IF NOT EXISTS auth_sessions (
    id                UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id           UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    refresh_hash      BYTEA NOT NULL UNIQUE,
    prev_refresh_hash BYTEA UNIQUE,
    user_agent        TEXT NOT NULL DEFAULT '',
    created_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    rotated_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    expires_at        TIMESTAMPTZ NOT NULL,
    revoked_at        TIMESTAMPTZ,
    CONSTRAINT auth_sessions_expiry_after_creation CHECK (expires_at > created_at)
);

CREATE INDEX IF NOT EXISTS auth_sessions_active_by_user
    ON auth_sessions (user_id) WHERE revoked_at IS NULL;
