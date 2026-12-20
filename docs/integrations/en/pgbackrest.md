English | **[Русский](../ru/pgbackrest.md)**

# pgBackRest

Store PostgreSQL backups in a DataSafeS3 bucket over the S3 API.

## Bucket

Create a dedicated bucket, for example `pgbackrest`. Versioning is optional. For ransomware resistance use **Immutable Backup Bucket** with tool **pgBackRest**.

## pgbackrest.conf

```ini
[global]
repo1-type=s3
repo1-path=/repo
repo1-s3-bucket=pgbackrest
repo1-s3-endpoint=datasafe.example.com
repo1-s3-region=us-east-1
repo1-s3-key=BACKUP_ACCESS_KEY
repo1-s3-key-secret=BACKUP_SECRET_KEY
repo1-s3-uri-style=path
repo1-storage-verify-tls=y

[db]
pg1-path=/var/lib/postgresql/16/main
```

Then:

```bash
pgbackrest --stanza=db stanza-create
pgbackrest --stanza=db backup
pgbackrest --stanza=db info
```

Use path-style URIs. Virtual-hosted bucket names are not supported.

Source: [https://gitverse.ru/DirektorBani/DataSafeS3](https://gitverse.ru/DirektorBani/DataSafeS3).
