-- The first tables of the control plane: organizations, clusters and the
-- enrolment of their agents. Every table carries org_id, so a future hosted
-- edition can scope every query to one organization.

-- +goose Up
CREATE TABLE organizations (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name       text NOT NULL UNIQUE,
    created_at timestamptz NOT NULL DEFAULT now()
);

-- Self-hosted installations have a single organization.
INSERT INTO organizations (name) VALUES ('default');

-- Caravan's certificate authority, one per organization. It signs the
-- client certificates of the agents and the agent gateway's certificate.
CREATE TABLE certificate_authorities (
    org_id      uuid PRIMARY KEY REFERENCES organizations (id) ON DELETE CASCADE,
    certificate text NOT NULL,           -- PEM
    private_key text NOT NULL,           -- PEM, encrypted with the server's secret key
    created_at  timestamptz NOT NULL DEFAULT now()
);

-- API tokens of the administrators, until users and roles exist (M5).
CREATE TABLE admin_tokens (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    org_id       uuid NOT NULL REFERENCES organizations (id) ON DELETE CASCADE,
    name         text NOT NULL,
    token_hash   bytea NOT NULL UNIQUE,  -- SHA-256 of a random 256-bit token
    created_at   timestamptz NOT NULL DEFAULT now(),
    last_used_at timestamptz
);

CREATE TABLE clusters (
    id               uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    org_id           uuid NOT NULL REFERENCES organizations (id) ON DELETE CASCADE,
    name             text NOT NULL,
    labels           jsonb NOT NULL DEFAULT '{}',
    created_at       timestamptz NOT NULL DEFAULT now(),
    updated_at       timestamptz NOT NULL DEFAULT now(),
    resource_version bigint NOT NULL DEFAULT 1,
    UNIQUE (org_id, name)
);

CREATE TABLE agents (
    id                     uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    org_id                 uuid NOT NULL REFERENCES organizations (id) ON DELETE CASCADE,
    cluster_id             uuid NOT NULL REFERENCES clusters (id) ON DELETE CASCADE,
    hostname               text NOT NULL DEFAULT '',
    version                text NOT NULL DEFAULT '',
    certificate_serial     text NOT NULL,
    certificate_expires_at timestamptz NOT NULL,
    enrolled_at            timestamptz NOT NULL DEFAULT now(),
    last_seen_at           timestamptz
);
CREATE INDEX agents_cluster_id ON agents (cluster_id);

-- Single-use tokens for "caravan agent join".
CREATE TABLE enrollment_tokens (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    org_id     uuid NOT NULL REFERENCES organizations (id) ON DELETE CASCADE,
    cluster_id uuid NOT NULL REFERENCES clusters (id) ON DELETE CASCADE,
    token_hash bytea NOT NULL UNIQUE,    -- SHA-256 of a random 256-bit secret
    created_at timestamptz NOT NULL DEFAULT now(),
    expires_at timestamptz NOT NULL,
    used_at    timestamptz,
    agent_id   uuid REFERENCES agents (id) ON DELETE SET NULL
);

-- +goose Down
DROP TABLE enrollment_tokens;
DROP TABLE agents;
DROP TABLE clusters;
DROP TABLE admin_tokens;
DROP TABLE certificate_authorities;
DROP TABLE organizations;
