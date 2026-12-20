ALTER TABLE audit_logs ADD COLUMN IF NOT EXISTS seq BIGINT NOT NULL DEFAULT 0;
ALTER TABLE audit_logs ADD COLUMN IF NOT EXISTS prev_hash TEXT NOT NULL DEFAULT '';
ALTER TABLE audit_logs ADD COLUMN IF NOT EXISTS hash TEXT NOT NULL DEFAULT '';
CREATE UNIQUE INDEX IF NOT EXISTS idx_audit_seq ON audit_logs(seq) WHERE seq > 0;

CREATE TABLE IF NOT EXISTS audit_chain_state (
    id SMALLINT PRIMARY KEY DEFAULT 1 CHECK (id = 1),
    seq BIGINT NOT NULL DEFAULT 0,
    hash TEXT NOT NULL DEFAULT '',
    count BIGINT NOT NULL DEFAULT 0
);
INSERT INTO audit_chain_state (id, seq, hash, count)
VALUES (1, 0, '', 0)
ON CONFLICT (id) DO NOTHING;

CREATE TABLE IF NOT EXISTS audit_checkpoints (
    id TEXT PRIMARY KEY,
    seq BIGINT NOT NULL,
    last_hash TEXT NOT NULL,
    record_count BIGINT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL,
    prev_checkpoint_hash TEXT NOT NULL DEFAULT '',
    hash TEXT NOT NULL,
    public_key TEXT NOT NULL,
    signature TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_audit_checkpoints_seq ON audit_checkpoints(seq);
