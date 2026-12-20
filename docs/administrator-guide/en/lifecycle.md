English | **[Русский](../ru/lifecycle.md)**

# Lifecycle policies

Automate expiration, noncurrent-version cleanup, storage-class transitions, and incomplete multipart abort per bucket.

## Flow

```mermaid
flowchart LR
  upload[Object uploaded]
  rules[Lifecycle rules in metadata]
  job[Leader worker]
  action[Expire / transition / abort]
  upload --> rules
  rules --> job
  job --> action
```

## Configuration

Console: bucket → **Lifecycle**. A rule can combine:

- Filter: `Prefix`, `Tag`, `And`, `ObjectSizeGreaterThan`, `ObjectSizeLessThan`
- `Expiration` (`Days` or `Date`) and `ExpiredObjectDeleteMarker`
- `NoncurrentVersionExpiration` including `NewerNoncurrentVersions`
- `Transition` and `NoncurrentVersionTransition` to Warm (`STANDARD_IA`) or Cold (`GLACIER`)
- `AbortIncompleteMultipartUpload`

The S3 API is `PUT/GET /{bucket}?lifecycle`. The worker runs on the cluster leader. `STORAGE_LIFECYCLE_DRY_RUN=true` logs planned actions without applying them. Prometheus: `datasafe_lifecycle_sweeps_total`, `datasafe_lifecycle_actions_total`, `datasafe_lifecycle_errors_total`, `datasafe_lifecycle_skipped_locked_total`.

Object Lock and legal hold skip expiration of a locked version.

## Related

- **Trash** — soft-deleted objects in `.datasafe-trash`
- **Object Lock** — legal hold and retention
- Immutable backup wizard: [Veeam v12](../../integrations/en/veeam-v12.md)

## Full guide

[Dashboard and buckets](../../en/user-guide/02-dashboard-and-buckets.md)
