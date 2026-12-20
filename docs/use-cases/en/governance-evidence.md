English | **[Русский](../ru/governance-evidence.md)**

# Governance evidence pack (operator checklist)

Assemble **operator evidence** for RFP / InfoSec review: what is stored, who did what, and what Object Lock currently protects.

The activity trail is a SHA-256 hash chain with signed checkpoints. One click in the console, `POST /api/v1/evidence-pack`, or `storage-cli evidence-pack` writes a zip whose `manifest.json` is signed with the server Ed25519 key.

## Prerequisites

- Admin role in the console (or Admin API JWT / API token with admin scope)
- A control bucket with Object Lock / retention configured (see [immutable backup](immutable-backup.md))
- Optional: `STORAGE_ACTIVITY_RETENTION_DAYS` (default **90**; set `0` to disable GC of old activity rows)
- Optional: `STORAGE_AUDIT_WORM_BUCKET` so checkpoints are copied into an Object Lock bucket

## Checklist (one working day)

1. **Enable Lock** on the control bucket (console → bucket → Settings, or Admin `PUT /api/v1/settings/buckets/{name}`).
2. **Upload** a test object; optionally set per-object retention via Admin API.
3. **Attempt delete** — expect HTTP 403 and an Activity row `object_delete_blocked` (Admin JSON delete **and** S3 SigV4 `DeleteObject`).
4. **Verify the chain** — `storage-cli audit verify` or `GET /api/v1/audit/verify`.
5. **Storage inventory (CSV)** — bucket Settings → *Storage inventory*, or:
   ```http
   POST /api/v1/inventory/jobs
   {"bucket":"backups","prefix":"prod/","format":"csv"}
   ```
   Then `GET /api/v1/inventory/jobs/{id}/download`. Optional `dest_bucket` / `dest_key` writes the same CSV as an object. `schedule` may be `manual`, `daily`, or `weekly`. Daily and weekly jobs also store an S3 Inventory configuration and write Parquet or CSV plus a manifest to the destination bucket.
6. **Activity export** — Administration → Activity → Export CSV/JSON (same filters as the UI), or:
   ```http
   GET /api/v1/activity/export?format=csv&period=30d&bucket=backups
   ```
   The export itself is logged as `activity_exported`.
7. **Signed evidence pack** — Activity → **Evidence pack**, or:
   ```http
   POST /api/v1/evidence-pack
   {"bucket":"backups","prefix":"prod/","period":"30d"}
   ```
   ```bash
   storage-cli evidence-pack -o evidence-pack.zip --bucket backups --prefix prod/
   ```

The zip contains:

- `audit/activity.json` — hash-chained activity export
- `audit/checkpoints.json` — signed checkpoint manifests
- `inventory/snapshot.csv` — bucket inventory snapshot
- `lock/retention.json` — Object Lock / retention configuration
- `sbom/reference.json` — SBOM reference (`https://gitverse.ru/DirektorBani/DataSafeS3/releases`)
- `manifest.json` and `manifest.sig` — SHA-256 of every file and an Ed25519 signature

### Helper script (Windows PowerShell)

```powershell
# Host PowerShell — against a running storage-server
$BaseUrl = "http://127.0.0.1:9000"
$tok = (Invoke-RestMethod -Method POST "$BaseUrl/api/v1/admin/login" `
  -ContentType "application/json" -Body '{"username":"admin","password":"admin"}').token
.\scripts\collect-evidence-pack.ps1 -BaseUrl $BaseUrl -Token $tok -Bucket backups -Prefix "prod/" -Period 30d
```

The signed one-click pack is `POST /api/v1/evidence-pack`. The PowerShell helper still assembles a folder from the older export endpoints.

## CSV columns (inventory)

`bucket`, `key`, `size`, `last_modified`, `storage_class`, `version_id`, `object_lock_enabled`, `bucket_retention_days`, `retention_mode`, `retention_until`, `legal_hold`

Hard cap: **100 000** objects per job (`truncated: true` if more). Jobs are in-memory until process restart; dest-bucket copies remain on storage.

## Activity trail retention

Hourly GC (plus one run at process start) deletes activity older than `STORAGE_ACTIVITY_RETENTION_DAYS` (Bolt and Postgres) only after a signed checkpoint covers those rows. Default 90 days. Ship copies of exports or enable the SIEM sink if you need long retention off-box.

## Related

- [Immutable backup](immutable-backup.md)
- [Audit / Activity](../../administrator-guide/en/audit.md)
- ADR-0004 Inventory jobs
