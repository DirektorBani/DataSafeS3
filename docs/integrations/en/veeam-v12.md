English | **[Русский](../ru/veeam-v12.md)**

# Veeam Backup & Replication v12

Use a dedicated DataSafeS3 bucket as an S3-compatible immutable repository.

## Bucket

1. In the Console open **Buckets → Immutable Backup Bucket**.
2. Choose **Veeam Backup & Replication v12**, retention mode **Compliance** or **Governance**, and the retention period.
3. The wizard enables versioning and Object Lock, writes lifecycle rules that abort incomplete multipart uploads after 7 days and expire noncurrent versions after 30 days (keeping 3 newer noncurrent versions), and stores a bucket policy template.

Manual equivalent:

- Create the bucket with Object Lock enabled.
- Keep versioning **Enabled**.
- Set default retention.
- Add lifecycle: `AbortIncompleteMultipartUpload` 7 days, `NoncurrentVersionExpiration` 30 days.

## Veeam

1. Add a backup repository of type **Object storage → S3 Compatible**.
2. Endpoint: `https://datasafe.example.com` (path-style). Region: `us-east-1`.
3. Use a dedicated access key, not the bootstrap root key.
4. Enable **Make backups immutable** and set the immutability period to match the bucket default retention.
5. Mount the repository and run a backup job, then a restore drill.

Source and packages: [https://gitverse.ru/DirektorBani/DataSafeS3](https://gitverse.ru/DirektorBani/DataSafeS3).

## Checks

- `GET /bucket?object-lock` reports Object Lock enabled.
- A delete of a locked restore point is denied until retention expires.
- Compatibility tests: `go test ./internal/api/s3/ -run TestBackupWorkflowCompatibility`.
