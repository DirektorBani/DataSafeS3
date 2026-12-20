-- S3 bucket replication configuration, object replication status, and rule filters.
CREATE TABLE IF NOT EXISTS bucket_replication (
    bucket TEXT PRIMARY KEY,
    role TEXT NOT NULL DEFAULT '',
    config JSONB NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

ALTER TABLE objects
    ADD COLUMN IF NOT EXISTS replication_status TEXT NOT NULL DEFAULT '';

ALTER TABLE site_replication_rules
    ADD COLUMN IF NOT EXISTS prefix TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS tags JSONB,
    ADD COLUMN IF NOT EXISTS priority INT NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS delete_marker_replication BOOLEAN NOT NULL DEFAULT TRUE,
    ADD COLUMN IF NOT EXISTS storage_class TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS s3_rule_id TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS s3_managed BOOLEAN NOT NULL DEFAULT FALSE,
    ADD COLUMN IF NOT EXISTS local_dest BOOLEAN NOT NULL DEFAULT FALSE,
    ADD COLUMN IF NOT EXISTS existing_object_replication BOOLEAN NOT NULL DEFAULT FALSE;

ALTER TABLE site_replication_rules DROP CONSTRAINT IF EXISTS site_repl_rules_peer_or_cluster;
ALTER TABLE site_replication_rules ADD CONSTRAINT site_repl_rules_peer_or_cluster CHECK (
    (peer_id IS NOT NULL AND trusted_cluster_id IS NULL AND local_dest = FALSE)
    OR (peer_id IS NULL AND trusted_cluster_id IS NOT NULL AND local_dest = FALSE)
    OR (peer_id IS NULL AND trusted_cluster_id IS NULL AND local_dest = TRUE)
);

ALTER TABLE replication_rules
    ADD COLUMN IF NOT EXISTS prefix TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS tags JSONB,
    ADD COLUMN IF NOT EXISTS priority INT NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS delete_marker_replication BOOLEAN NOT NULL DEFAULT TRUE,
    ADD COLUMN IF NOT EXISTS storage_class TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS s3_rule_id TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS s3_managed BOOLEAN NOT NULL DEFAULT FALSE,
    ADD COLUMN IF NOT EXISTS existing_object_replication BOOLEAN NOT NULL DEFAULT FALSE;
