English | **[Русский](../ru/audit.md)**

# Audit and activity log

![Activity](../../images/screenshots/en/activity.png)

DataSafeS3 records administrative and data-plane actions in the **Activity** log. Each row is sealed into a SHA-256 hash chain: the row stores `seq`, `prev_hash`, and `hash`. Appends are serialized so concurrent writers cannot fork the chain.

## Events

- User/bucket/object CRUD
- Settings changes, login events
- Share link creation
- Gateway replication triggers
- Checkpoint and evidence-pack creation (`audit_checkpoint`, `evidence_pack_created`)

## Tamper evidence

On first start the server creates an Ed25519 key at `$STORAGE_DATA_DIR/audit-signing.ed25519`. It periodically writes a signed checkpoint of the chain head (`STORAGE_AUDIT_CHECKPOINT_INTERVAL`, default `1h`; also after every `STORAGE_AUDIT_CHECKPOINT_EVERY` records, default 500).

When `STORAGE_AUDIT_WORM_BUCKET` or **Administrator settings → WORM / Object Lock bucket** names a bucket, each checkpoint JSON is stored as `audit/checkpoints/<id>.json` in that bucket. Enable Object Lock on the bucket if the copies must be immutable.

Retention GC (`STORAGE_ACTIVITY_RETENTION_DAYS`) deletes only rows already covered by a signed checkpoint. Verification of the remaining suffix uses that checkpoint as the new anchor.

```http
GET  /api/v1/audit/status
GET  /api/v1/audit/verify
GET  /api/v1/audit/checkpoints
GET  /api/v1/audit/pubkey
POST /api/v1/audit/checkpoint
```

```bash
storage-cli audit verify
storage-cli audit verify --file activity.json --checkpoints checkpoints.json --pubkey <hex>
storage-cli audit checkpoint
```

`audit verify` reports deletion (seq gap), insertion (duplicate seq or id), and modification (hash mismatch). A broken checkpoint signature fails the same command.

## Console

**Administration → Activity** — filter by action, user, resource; **Export CSV / JSON** downloads the filtered trail (admin-only). CSV includes `seq`, `prev_hash`, and `hash`. The export is itself logged as `activity_exported`.

**Evidence pack** downloads a zip with the activity chain, checkpoints, inventory snapshot, Object Lock configuration, SBOM reference, and a signed `manifest.json`.

Object Lock / retention changes and blocked deletes appear as `object_lock_changed`, `object_retention_set`, `versioning_changed`, `object_delete_blocked` (Admin JSON delete and S3 SigV4 `DeleteObject`).

## API

```http
GET /api/v1/activity?limit=100
GET /api/v1/activity/export?format=csv&period=30d&bucket=backups
POST /api/v1/evidence-pack
```

Storage inventory (CSV listing with Lock fields):

```http
POST /api/v1/inventory/jobs
GET  /api/v1/inventory/jobs/{id}
GET  /api/v1/inventory/jobs/{id}/download
```

Operator checklist: [Governance evidence pack](../../use-cases/en/governance-evidence.md).

## Activity retention

`STORAGE_ACTIVITY_RETENTION_DAYS` (default 90; `0` disables purge). Hourly GC on Bolt and Postgres. Purge runs only after a checkpoint covers the rows being removed.

## SIEM delivery

Native SIEM delivery is separate from application log sinks. Configure **Settings → Event delivery → Native SIEM sink**, or:

```
STORAGE_SIEM_ENABLED=true
STORAGE_SIEM_ADDRESS=siem.example:6514
STORAGE_SIEM_PROTOCOL=tls
STORAGE_SIEM_FORMAT=cef
STORAGE_SIEM_TLS_CA_FILE=/etc/datasafe/siem-ca.pem
STORAGE_SIEM_TLS_CERT_FILE=/etc/datasafe/siem-client.pem
STORAGE_SIEM_TLS_KEY_FILE=/etc/datasafe/siem-client.key
```

Transport is Syslog RFC 5424 over TCP or TLS, with optional mTLS. Payload formats: `rfc5424`, `cef`, `leef` (MaxPatrol SIEM, KUMA, ELK, Splunk). Prometheus: `datasafe_siem_delivered_total`, `datasafe_siem_failed_total`, `datasafe_siem_retries_total`.

## External logging

Duplicate structured JSON logs to Syslog, Loki, Elasticsearch, or Webhook — **Settings → External logging**.

See [operations guide — monitoring](../../operations-guide/en/monitoring.md).
