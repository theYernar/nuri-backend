-- name: CreateUser :one
INSERT INTO users (id, name, token_hash, invite_code, platform, push_token, timezone)
VALUES ($1, $2, $3, $4, $5, $6, $7)
RETURNING *;

-- name: GetUserByID :one
SELECT * FROM users
WHERE id = $1;

-- name: GetUserByTokenHash :one
SELECT * FROM users
WHERE token_hash = $1;

-- name: GetUserByInviteCode :one
SELECT * FROM users
WHERE invite_code = $1;

-- name: LockUserByID :one
SELECT * FROM users
WHERE id = $1
FOR UPDATE;

-- name: LockUsersByIDs :many
SELECT * FROM users
WHERE id = ANY($1::uuid[])
ORDER BY id ASC
FOR UPDATE;

-- name: UpdateUserProfile :one
UPDATE users
SET name = $2, timezone = $3
WHERE id = $1
RETURNING *;

-- name: UpdateUserAvatar :one
UPDATE users
SET avatar_key = $2
WHERE id = $1
RETURNING *;

-- name: UpdateUserPushToken :exec
UPDATE users
SET push_token = $2, platform = $3
WHERE id = $1;

-- name: ClearUserPushToken :exec
UPDATE users
SET push_token = NULL
WHERE id = $1 AND push_token = $2;

-- name: UpdateUserInviteCode :one
UPDATE users
SET invite_code = $2
WHERE id = $1
RETURNING *;

-- name: SetUserPaired :exec
UPDATE users
SET pair_id = $2, invite_code = NULL
WHERE id = $1;

-- name: SetUserUnpaired :exec
UPDATE users
SET pair_id = NULL, invite_code = $2
WHERE id = $1;

-- name: TouchUserLastSeen :exec
UPDATE users
SET last_seen_at = now()
WHERE id = $1;

-- name: DeleteUser :exec
DELETE FROM users
WHERE id = $1;

-- name: DeleteInactiveUnpairedUsers :many
DELETE FROM users
WHERE pair_id IS NULL AND last_seen_at < $1
RETURNING id, avatar_key;

-- name: ListAllMediaKeys :many
SELECT avatar_key::text AS key FROM users WHERE avatar_key IS NOT NULL
UNION
SELECT image_key::text AS key FROM moments WHERE image_key IS NOT NULL
UNION
SELECT thumb_key::text AS key FROM moments WHERE thumb_key IS NOT NULL;
