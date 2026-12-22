-- name: GetAgent :one
SELECT * FROM agents WHERE id = $1 AND org_id = $2 AND cluster_id = $3;

-- name: TouchAgent :exec
UPDATE agents SET last_seen_at = now(), hostname = $2, version = $3 WHERE id = $1;

-- name: SeenAgent :exec
UPDATE agents SET last_seen_at = now() WHERE id = $1;

-- name: RenewAgentCertificate :exec
UPDATE agents SET certificate_serial = $2, certificate_expires_at = $3 WHERE id = $1;

-- name: UpsertApplicationStatus :exec
INSERT INTO application_status (
    org_id, cluster_id, name, project, namespace, sync_status, health_status, health_message,
    target_revision, deployed_revision, revision_message, auto_sync, operation_phase, operation_message, operation, reported_at
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, now())
ON CONFLICT (cluster_id, name) DO UPDATE SET
    project = EXCLUDED.project, namespace = EXCLUDED.namespace,
    sync_status = EXCLUDED.sync_status, health_status = EXCLUDED.health_status,
    health_message = EXCLUDED.health_message, target_revision = EXCLUDED.target_revision,
    deployed_revision = EXCLUDED.deployed_revision, revision_message = EXCLUDED.revision_message,
    auto_sync = EXCLUDED.auto_sync, operation_phase = EXCLUDED.operation_phase,
    operation_message = EXCLUDED.operation_message, operation = EXCLUDED.operation, reported_at = now();

-- name: DeleteApplicationStatusExcept :exec
-- Forgets the applications an agent no longer reports.
DELETE FROM application_status WHERE cluster_id = $1 AND NOT (name = ANY(@names::text[]));

-- name: ListApplicationStatus :many
SELECT s.*, c.name AS cluster_name FROM application_status s JOIN clusters c ON c.id = s.cluster_id
WHERE s.org_id = @org_id AND (sqlc.narg(cluster_id)::uuid IS NULL OR s.cluster_id = sqlc.narg(cluster_id))
    AND (sqlc.narg(name)::text IS NULL OR s.name = sqlc.narg(name))
ORDER BY s.name, c.name;

-- name: ClusterHasOnlineAgent :one
-- Whether an agent of the cluster sent a heartbeat in the last seconds.
SELECT EXISTS (
    SELECT 1 FROM agents
    WHERE cluster_id = $1 AND last_seen_at > now() - make_interval(secs => @seconds::float8)
      AND (disconnected_at IS NULL OR disconnected_at < last_seen_at)
);

-- name: MarkAgentDisconnected :exec
UPDATE agents SET disconnected_at = now() WHERE id = $1;
