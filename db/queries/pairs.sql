-- name: CreatePair :one
INSERT INTO pairs (id, user_a_id, user_b_id, started_on)
VALUES ($1, $2, $3, $4)
RETURNING *;

-- name: GetPairByID :one
SELECT * FROM pairs
WHERE id = $1;

-- name: LockPairByID :one
SELECT * FROM pairs
WHERE id = $1
FOR UPDATE;

-- name: UpdatePairStartedOn :one
UPDATE pairs
SET started_on = $2
WHERE id = $1
RETURNING *;

-- name: DeletePair :exec
DELETE FROM pairs
WHERE id = $1;
