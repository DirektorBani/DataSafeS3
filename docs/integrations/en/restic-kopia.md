English | **[Русский](../ru/restic-kopia.md)**

# restic and Kopia

Both tools store content-addressed blobs in S3. DataSafeS3 needs path-style addressing, SigV4, list, multipart upload, and `DeleteObjects` for prune.

## Bucket

Create `backups` or use **Immutable Backup Bucket** with **restic** or **Kopia**. Versioning plus Object Lock keeps restore points if a prune is issued with a compromised key; restic prune itself still needs delete permission on unlocked objects.

## restic

```bash
export AWS_ACCESS_KEY_ID=BACKUP_ACCESS_KEY
export AWS_SECRET_ACCESS_KEY=BACKUP_SECRET_KEY
export AWS_DEFAULT_REGION=us-east-1
export RESTIC_REPOSITORY='s3:https://datasafe.example.com/backups/restic'
restic init
restic backup /data
restic snapshots
restic forget --keep-last 7 --prune
```

## Kopia

```bash
kopia repository create s3 \
  --bucket=backups \
  --prefix=kopia/ \
  --endpoint=datasafe.example.com \
  --access-key=BACKUP_ACCESS_KEY \
  --secret-access-key=BACKUP_SECRET_KEY \
  --region=us-east-1
kopia snapshot create /data
kopia snapshot list
```

If the endpoint is HTTP in a lab, add `--disable-tls`.

Source: [https://gitverse.ru/DirektorBani/DataSafeS3](https://gitverse.ru/DirektorBani/DataSafeS3).

Automated check: `go test ./internal/api/s3/ -run 'TestS3ClientCompatibility|TestBackupWorkflowCompatibility'`.
