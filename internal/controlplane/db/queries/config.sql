-- name: ListRepositories :many
SELECT * FROM repositories WHERE org_id = $1 ORDER BY name;

-- name: GetRepository :one
SELECT * FROM repositories WHERE org_id = $1 AND name = $2;

-- name: UpsertRepository :one
INSERT INTO repositories (org_id, name, url, spec) VALUES ($1, $2, $3, $4)
ON CONFLICT (org_id, name) DO UPDATE SET url = EXCLUDED.url, spec = EXCLUDED.spec, updated_at = now()
RETURNING *;

-- name: InsertRepository :execrows
-- Inserts nothing when the name is taken.
INSERT INTO repositories (org_id, name, url, spec) VALUES ($1, $2, $3, $4)
ON CONFLICT (org_id, name) DO NOTHING;

-- name: DeleteRepository :execrows
DELETE FROM repositories WHERE org_id = $1 AND name = $2;

-- name: ListAllApplications :many
SELECT a.*, c.name AS cluster_name FROM applications a JOIN clusters c ON c.id = a.cluster_id
WHERE a.org_id = $1 ORDER BY a.name;

-- name: ListClusterApplications :many
SELECT * FROM applications WHERE cluster_id = $1 ORDER BY name;

-- name: GetApplication :one
SELECT a.*, c.name AS cluster_name FROM applications a JOIN clusters c ON c.id = a.cluster_id
WHERE a.org_id = $1 AND a.name = $2;

-- name: UpsertApplication :one
-- Moving an application to another cluster is a change of cluster_id.
INSERT INTO applications (org_id, cluster_id, name, spec) VALUES ($1, $2, $3, $4)
ON CONFLICT (org_id, name) DO UPDATE SET
    cluster_id = EXCLUDED.cluster_id, spec = EXCLUDED.spec, updated_at = now(),
    resource_version = applications.resource_version + 1
RETURNING *;

-- name: InsertApplication :execrows
-- Inserts nothing when the name is taken.
INSERT INTO applications (org_id, cluster_id, name, spec) VALUES ($1, $2, $3, $4)
ON CONFLICT (org_id, name) DO NOTHING;

-- name: DeleteApplication :one
DELETE FROM applications WHERE org_id = $1 AND name = $2 RETURNING cluster_id;

-- name: BumpClusterConfig :one
UPDATE clusters SET config_version = config_version + 1 WHERE id = $1 RETURNING config_version;

-- name: BumpOrgConfig :many
-- A repository change concerns every cluster of the organization.
UPDATE clusters SET config_version = config_version + 1 WHERE org_id = $1 RETURNING id;

-- name: GetClusterConfigVersion :one
SELECT config_version FROM clusters WHERE id = $1;

-- name: SetAgentConfig :exec
UPDATE agents SET config_version = $2, config_error = $3 WHERE id = $1;

-- name: NotifyConfig :exec
-- Sent on commit: the replicas send the new configuration to the agents of
-- these clusters (a JSON array of IDs).
SELECT pg_notify('caravan_config', @clusters::text);
