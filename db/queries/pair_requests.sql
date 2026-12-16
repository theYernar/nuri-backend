-- name: CreatePairRequest :one
INSERT INTO pair_requests (id, requester_id, owner_id, code, expires_at)
VALUES ($1, $2, $3, $4, $5)
RETURNING *;

-- name: GetPairRequestByID :one
SELECT * FROM pair_requests
WHERE id = $1;

-- name: GetActivePairRequestByUser :one
SELECT * FROM pair_requests
WHERE (requester_id = $1 OR owner_id = $1)
  AND expires_at > now()
LIMIT 1;

-- name: HasActivePairRequestForUser :one
SELECT EXISTS (
    SELECT 1 FROM pair_requests
    WHERE (requester_id = $1 OR owner_id = $1)
      AND expires_at > now()
);

-- name: HasActivePairRequestForCode :one
SELECT EXISTS (
    SELECT 1 FROM pair_requests
    WHERE code = $1
      AND expires_at > now()
);

-- name: LockActivePairRequestByIDForOwner :one
SELECT * FROM pair_requests
WHERE id = $1
  AND owner_id = $2
  AND expires_at > now()
FOR UPDATE;

-- name: LockActivePairRequestByIDForRequester :one
SELECT * FROM pair_requests
WHERE id = $1
  AND requester_id = $2
  AND expires_at > now()
FOR UPDATE;

-- name: DeletePairRequestByID :exec
DELETE FROM pair_requests
WHERE id = $1;

-- name: DeleteIncomingPairRequestByOwner :many
DELETE FROM pair_requests
WHERE owner_id = $1
RETURNING *;

-- name: DeletePairRequestsByUser :many
DELETE FROM pair_requests
WHERE requester_id = $1 OR owner_id = $1
RETURNING *;

-- name: DeleteExpiredPairRequestsForUsers :many
DELETE FROM pair_requests
WHERE expires_at <= now()
  AND (requester_id = ANY($1::uuid[]) OR owner_id = ANY($1::uuid[]))
RETURNING *;

-- name: DeleteExpiredPairRequests :many
DELETE FROM pair_requests
WHERE expires_at <= now()
RETURNING *;
