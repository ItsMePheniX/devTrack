-- name: CreateHuman :one
INSERT INTO users (kind, email, password_hash, full_name)
VALUES ('human', @email::text, @password_hash::text, @full_name)
RETURNING *;

-- name: CreateAgent :one
INSERT INTO users (kind, full_name, api_key_hash, created_by)
VALUES ('agent', @full_name, @api_key_hash::bytea, @created_by)
RETURNING *;

-- name: GetUserByID :one
SELECT * FROM users WHERE id = $1;

-- name: GetHumanByEmail :one
SELECT * FROM users WHERE email = @email::text AND kind = 'human';

-- name: GetAgentByKeyHash :one
SELECT * FROM users WHERE api_key_hash = @api_key_hash::bytea AND kind = 'agent';

-- name: SetAgentKeyHash :execrows
UPDATE users SET api_key_hash = @api_key_hash::bytea, updated_at = now()
WHERE id = @id AND kind = 'agent';

-- name: CreateOAuthHuman :one
INSERT INTO users (kind, email, full_name, avatar_url)
VALUES ('human', @email::text, @full_name, sqlc.narg('avatar_url'))
RETURNING *;

-- name: UpdateProfile :one
UPDATE users SET full_name = @full_name, avatar_url = sqlc.narg('avatar_url'), updated_at = now()
WHERE id = @id AND kind = 'human'
RETURNING *;

-- name: SetPassword :execrows
UPDATE users SET password_hash = @password_hash::text, updated_at = now()
WHERE id = @id AND kind = 'human';
