-- 0004: sign in with Google and GitHub.
--
-- A human may now have no password (they only ever signed in through a
-- provider). Password login already refuses users without a hash.
-- Existing rows are untouched; the constraint only gets looser.
ALTER TABLE users DROP CONSTRAINT users_credentials_by_kind;
ALTER TABLE users ADD CONSTRAINT users_credentials_by_kind CHECK (
    (kind = 'human' AND email IS NOT NULL AND api_key_hash IS NULL)
 OR (kind = 'agent' AND email IS NULL AND password_hash IS NULL AND api_key_hash IS NOT NULL)
);

-- One row per provider account linked to a user. subject is the provider's
-- stable user id (Google "sub", GitHub numeric id), never the email, which
-- the user can change at the provider.
CREATE TABLE IF NOT EXISTS user_identities (
    provider   TEXT NOT NULL CHECK (provider IN ('google', 'github')),
    subject    TEXT NOT NULL CHECK (length(subject) BETWEEN 1 AND 255),
    user_id    UUID NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    email      TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (provider, subject),
    -- One account per provider per user.
    UNIQUE (user_id, provider)
);
