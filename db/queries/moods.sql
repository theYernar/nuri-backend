-- name: GetMoodByUser :one
SELECT * FROM moods
WHERE user_id = $1;

-- name: ListMoodsByUsers :many
SELECT * FROM moods
WHERE user_id = ANY($1::uuid[]);

-- name: UpsertMood :one
INSERT INTO moods (user_id, emoji, text, updated_at)
VALUES ($1, $2, $3, now())
ON CONFLICT (user_id)
DO UPDATE SET emoji = EXCLUDED.emoji, text = EXCLUDED.text, updated_at = now()
RETURNING *;

-- name: DeleteMood :exec
DELETE FROM moods
WHERE user_id = $1;

-- name: DeleteMoodsByUsers :exec
DELETE FROM moods
WHERE user_id = ANY($1::uuid[]);
