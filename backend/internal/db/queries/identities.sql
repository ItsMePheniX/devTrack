-- name: GetUserByIdentity :one
SELECT u.* FROM user_identities i
JOIN users u ON u.id = i.user_id
WHERE i.provider = @provider AND i.subject = @subject AND u.kind = 'human';

-- name: CreateIdentity :exec
INSERT INTO user_identities (provider, subject, user_id, email)
VALUES (@provider, @subject, @user_id, @email);

-- name: ListIdentitiesForUser :many
SELECT provider, email, created_at FROM user_identities
WHERE user_id = @user_id
ORDER BY provider;

-- name: GetIdentityOwner :one
SELECT user_id FROM user_identities WHERE provider = @provider AND subject = @subject;
