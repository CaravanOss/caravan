-- name: ListClusters :many
SELECT * FROM clusters WHERE org_id = $1 ORDER BY name;

-- name: GetClusterByName :one
SELECT * FROM clusters WHERE org_id = $1 AND name = $2;

-- name: CreateCluster :one
INSERT INTO clusters (org_id, name, labels) VALUES ($1, $2, $3) RETURNING *;

-- name: DeleteCluster :execrows
DELETE FROM clusters WHERE org_id = $1 AND name = $2;

-- name: ListAgents :many
SELECT * FROM agents WHERE org_id = $1 ORDER BY enrolled_at;

-- name: CreateEnrollmentToken :one
INSERT INTO enrollment_tokens (org_id, cluster_id, token_hash, expires_at)
VALUES ($1, $2, $3, $4)
RETURNING *;

-- name: ClaimEnrollmentToken :one
-- Marks a valid token as used, so it works only once even with concurrent
-- requests.
UPDATE enrollment_tokens SET used_at = now()
WHERE token_hash = $1 AND used_at IS NULL AND expires_at > now()
RETURNING *;

-- name: CreateAgent :one
INSERT INTO agents (id, org_id, cluster_id, hostname, version, certificate_serial, certificate_expires_at)
VALUES ($1, $2, $3, $4, $5, $6, $7)
RETURNING *;

-- name: SetEnrollmentTokenAgent :exec
UPDATE enrollment_tokens SET agent_id = $2 WHERE id = $1;

-- name: GetClusterByID :one
SELECT * FROM clusters WHERE id = $1;
