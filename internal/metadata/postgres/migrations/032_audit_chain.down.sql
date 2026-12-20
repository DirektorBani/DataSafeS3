DROP TABLE IF EXISTS audit_checkpoints;
DROP TABLE IF EXISTS audit_chain_state;
DROP INDEX IF EXISTS idx_audit_seq;
ALTER TABLE audit_logs DROP COLUMN IF EXISTS hash;
ALTER TABLE audit_logs DROP COLUMN IF EXISTS prev_hash;
ALTER TABLE audit_logs DROP COLUMN IF EXISTS seq;
