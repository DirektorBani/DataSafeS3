English | **[Русский](../ru/data-integrity.md)**

# Data integrity

DataSafeS3 records checksums of **stored bytes** (ciphertext when the object is sealed) and can recompute them later. This detects silent disk corruption (bit-rot). It does not replace backups, and it does not prove that a client uploaded the bytes it intended.

Repository: [https://gitverse.ru/DirektorBani/DataSafeS3](https://gitverse.ru/DirektorBani/DataSafeS3)

## What is stored

On PUT, multipart complete, and copy, the server hashes the bytes written to the object backend:

| Field | Meaning |
|-------|---------|
| `checksum_sha256` | Hex SHA-256 of stored bytes |
| `checksum_crc64nvme` | Base64 CRC64NVME of stored bytes |
| `etag` | MD5 of stored bytes (existing S3 ETag) |

Objects written before this feature have an empty SHA-256. The scrubber then falls back to the ETag (MD5). After a successful check it records SHA-256 and CRC64NVME. That first check only shows that the current bytes still match the stored ETag. It cannot prove the object was intact at PUT time.

## Background scrubber

The scrubber is on by default. It walks every object version, reads stored bytes, recomputes checksums, and compares them with metadata.

| Variable | Default | Role |
|----------|---------|------|
| `STORAGE_SCRUB_ENABLED` | `true` | Background loop |
| `STORAGE_SCRUB_INTERVAL` | `6h` | Time between scheduled runs |
| `STORAGE_SCRUB_BYTES_PER_SEC` | `33554432` (32 MiB/s) | Rate limit so scrub I/O does not starve foreground S3 |
| `STORAGE_SCRUB_AUTO_HEAL` | `true` | Attempt repair after a mismatch |
| `STORAGE_SCRUB_READ_VERIFY` | `false` | Server-wide GET verification |
| `STORAGE_SCRUB_REPORT_KEY` | empty | HMAC key for signed reports; empty uses `STORAGE_JWT_SECRET` |

In an HA group only the leader runs the scheduled scrub. A follower still answers a manual `POST /api/v1/scrub/run`. Each node hashes the bytes on **its own disk**.

## Optional GET verification

When `STORAGE_SCRUB_READ_VERIFY=true` or the bucket setting `read_verify` is on, GET hashes the full stored object before decrypting and serving it. Range requests still hash the whole object. A mismatch returns S3 `InternalError` after auto-heal fails. With verification off, GET still serves the bytes on disk, including a corrupt copy. Peer intake already checks the ETag before it keeps a replica.

## Auto-heal

After a mismatch the server tries, in order:

1. Erasure reconstruction that matches the recorded checksum (lab erasure backend). Missing shards were already rebuilt by the existing heal worker; this path also covers a present but corrupt shard when parity allows.
2. HA peer copy (`FetchStoredObject`), which accepts only bytes that match metadata.

A single-node filesystem backend has no second copy. Heal then fails and the object is marked `quarantined`. Repair is recorded as `repaired`.

## Signed verification reports

`POST /api/v1/buckets/{bucket}/verify` scans that bucket and returns JSON:

```json
{
  "manifest": { "version": 1, "bucket": "…", "objects": [], "summary": {} },
  "signature": "<hex HMAC-SHA256 of the canonical manifest>",
  "key_id": "storage-jwt"
}
```

`GET /api/v1/buckets/{bucket}/verify/report` returns the last report. Auditors recompute the HMAC with the same key the server used. Keep that key secret; anyone who has it can forge a report.

CLI (admin login):

```
storage-cli scrub status
storage-cli scrub run --bucket my-bucket
storage-cli scrub verify my-bucket --out report.json
storage-cli scrub report my-bucket --out report.json
```

Set `DATASAFE_ADMIN_TOKEN` or `DATASAFE_ADMIN_USER` / `DATASAFE_ADMIN_PASSWORD`.

## Console

**Settings → Integrity** shows scrubber status and **Run scrub now**. Bucket settings include **Verify checksums on GET**. Bucket **Settings** has **Verify bucket** and **Download report**.

## Metrics

| Metric | Type |
|--------|------|
| `datasafe_scrub_objects_scanned_total` | counter |
| `datasafe_scrub_bytes_scanned_total` | counter |
| `datasafe_scrub_corruptions_detected_total` | counter |
| `datasafe_scrub_auto_healed_total` | counter |
| `datasafe_scrub_last_run_duration_seconds` | gauge |
| `datasafe_scrub_last_run_timestamp_seconds` | gauge |

Grafana overview dashboard includes a **Bit-rot scrubber** row.

## Limits

- Checksums cover stored bytes, not client-side plaintext after a later transform.
- MD5 ETags are weaker than SHA-256 against deliberate collisions; new objects store SHA-256.
- Auto-heal needs a healthy replica or erasure reconstruction. One disk with one copy cannot repair itself.
- GET verification is optional and costs a full read of the object.
