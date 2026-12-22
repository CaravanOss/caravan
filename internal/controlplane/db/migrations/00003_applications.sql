-- Applications and repositories, defined in the control plane and sent to
-- the agents. Specs are the agent's configuration documents, in JSON;
-- secrets inside them are encrypted with the server's secret key.

-- +goose Up
CREATE TABLE repositories (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    org_id     uuid NOT NULL REFERENCES organizations (id) ON DELETE CASCADE,
    name       text NOT NULL,
    url        text NOT NULL,
    spec       jsonb NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (org_id, name),
    UNIQUE (org_id, url)
);

CREATE TABLE applications (
    id               uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    org_id           uuid NOT NULL REFERENCES organizations (id) ON DELETE CASCADE,
    cluster_id       uuid NOT NULL REFERENCES clusters (id) ON DELETE CASCADE,
    name             text NOT NULL,
    spec             jsonb NOT NULL,
    created_at       timestamptz NOT NULL DEFAULT now(),
    updated_at       timestamptz NOT NULL DEFAULT now(),
    resource_version bigint NOT NULL DEFAULT 1,
    UNIQUE (org_id, name)
);
CREATE INDEX applications_cluster_id ON applications (cluster_id);

-- Each change to what a cluster deploys makes a new version, sent to its
-- agent. The agent says which version it runs, or why it refused one.
ALTER TABLE clusters ADD COLUMN config_version bigint NOT NULL DEFAULT 1;
ALTER TABLE agents ADD COLUMN config_version bigint NOT NULL DEFAULT 0;
ALTER TABLE agents ADD COLUMN config_error text NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE agents DROP COLUMN config_error;
ALTER TABLE agents DROP COLUMN config_version;
ALTER TABLE clusters DROP COLUMN config_version;
DROP TABLE applications;
DROP TABLE repositories;
