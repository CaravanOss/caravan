-- name: DefaultOrganization :one
SELECT * FROM organizations WHERE name = 'default';

-- name: GetCertificateAuthority :one
SELECT * FROM certificate_authorities WHERE org_id = $1;

-- name: CreateCertificateAuthority :execrows
-- Two servers starting at once may both try: the first one wins.
INSERT INTO certificate_authorities (org_id, certificate, private_key)
VALUES ($1, $2, $3)
ON CONFLICT (org_id) DO NOTHING;

-- name: CountAdminTokens :one
SELECT count(*) FROM admin_tokens WHERE org_id = $1;

-- name: CreateAdminToken :one
INSERT INTO admin_tokens (org_id, name, token_hash) VALUES ($1, $2, $3) RETURNING *;

-- name: DeleteAdminTokens :exec
DELETE FROM admin_tokens WHERE org_id = $1;

-- name: UseAdminToken :one
UPDATE admin_tokens SET last_used_at = now()
WHERE token_hash = $1
RETURNING org_id;
