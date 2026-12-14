-- The applications of each cluster, as its agent last reported them. The
-- agent is the source of truth for live state: this is a copy for the API.

-- +goose Up
-- When an agent's connection ended. It is connected when its last heartbeat
-- is recent and later than this.
ALTER TABLE agents ADD COLUMN disconnected_at timestamptz;

CREATE TABLE application_status (
    org_id            uuid NOT NULL REFERENCES organizations (id) ON DELETE CASCADE,
    cluster_id        uuid NOT NULL REFERENCES clusters (id) ON DELETE CASCADE,
    name              text NOT NULL,
    project           text NOT NULL DEFAULT '',
    namespace         text NOT NULL DEFAULT '',
    sync_status       text NOT NULL DEFAULT 'Unknown',
    health_status     text NOT NULL DEFAULT 'Unknown',
    health_message    text NOT NULL DEFAULT '',
    target_revision   text NOT NULL DEFAULT '',
    deployed_revision text NOT NULL DEFAULT '',
    revision_message  text NOT NULL DEFAULT '',
    auto_sync         boolean NOT NULL DEFAULT false,
    operation_phase   text NOT NULL DEFAULT '',
    operation_message text NOT NULL DEFAULT '',
    reported_at       timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (cluster_id, name)
);

-- +goose Down
DROP TABLE application_status;
ALTER TABLE agents DROP COLUMN disconnected_at;
