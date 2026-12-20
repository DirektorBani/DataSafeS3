ALTER TABLE audit_logs ADD COLUMN IF NOT EXISTS client_cert_cn TEXT;
ALTER TABLE audit_logs ADD COLUMN IF NOT EXISTS client_cert_san TEXT;
