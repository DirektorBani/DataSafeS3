ALTER TABLE replication_rules
    DROP COLUMN IF EXISTS prefix,
    DROP COLUMN IF EXISTS tags,
    DROP COLUMN IF EXISTS priority,
    DROP COLUMN IF EXISTS delete_marker_replication,
    DROP COLUMN IF EXISTS storage_class,
    DROP COLUMN IF EXISTS s3_rule_id,
    DROP COLUMN IF EXISTS s3_managed,
    DROP COLUMN IF EXISTS existing_object_replication;

ALTER TABLE site_replication_rules DROP CONSTRAINT IF EXISTS site_repl_rules_peer_or_cluster;
ALTER TABLE site_replication_rules ADD CONSTRAINT site_repl_rules_peer_or_cluster CHECK (
    (peer_id IS NOT NULL AND trusted_cluster_id IS NULL)
    OR (peer_id IS NULL AND trusted_cluster_id IS NOT NULL)
);

ALTER TABLE site_replication_rules
    DROP COLUMN IF EXISTS prefix,
    DROP COLUMN IF EXISTS tags,
    DROP COLUMN IF EXISTS priority,
    DROP COLUMN IF EXISTS delete_marker_replication,
    DROP COLUMN IF EXISTS storage_class,
    DROP COLUMN IF EXISTS s3_rule_id,
    DROP COLUMN IF EXISTS s3_managed,
    DROP COLUMN IF EXISTS local_dest,
    DROP COLUMN IF EXISTS existing_object_replication;

ALTER TABLE objects DROP COLUMN IF EXISTS replication_status;

DROP TABLE IF EXISTS bucket_replication;
