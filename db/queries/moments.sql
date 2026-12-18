-- name: CreateMoment :one
INSERT INTO moments (id, pair_id, sender_id, type, source, image_key, thumb_key, width, height, text, bg_color)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
RETURNING *;

-- name: GetMomentByID :one
SELECT * FROM moments
WHERE id = $1;

-- name: GetMomentByPairAndSender :one
SELECT * FROM moments
WHERE pair_id = $1 AND sender_id = $2;

-- name: ListMomentsByPair :many
SELECT * FROM moments
WHERE pair_id = $1;

-- name: DeleteMomentByPairAndSender :many
DELETE FROM moments
WHERE pair_id = $1 AND sender_id = $2
RETURNING image_key, thumb_key;

-- name: UpsertReaction :one
INSERT INTO reactions (moment_id, reactor_id, emoji)
VALUES ($1, $2, $3)
ON CONFLICT (moment_id)
DO UPDATE SET emoji = EXCLUDED.emoji, created_at = now()
RETURNING *;

-- name: GetReactionByMoment :one
SELECT * FROM reactions
WHERE moment_id = $1;

-- name: ListReactionsByPair :many
SELECT r.*
FROM reactions r
JOIN moments m ON m.id = r.moment_id
WHERE m.pair_id = $1;

-- name: DeleteReaction :execrows
DELETE FROM reactions
WHERE moment_id = $1 AND reactor_id = $2;

-- name: MarkReactionNotified :execrows
INSERT INTO reaction_notifications (moment_id, reactor_id, emoji)
VALUES ($1, $2, $3)
ON CONFLICT (moment_id, reactor_id, emoji) DO NOTHING;
