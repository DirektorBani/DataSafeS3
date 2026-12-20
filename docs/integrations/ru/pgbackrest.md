**[English](../en/pgbackrest.md)** | Русский

# pgBackRest

Хранение резервных копий PostgreSQL в бакете DataSafeS3 по API S3.

## Бакет

Создайте отдельный бакет, например `pgbackrest`. Версионирование необязательно. Для защиты от шифровальщиков используйте **Бакет неизменяемых копий** и программу **pgBackRest**.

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

Затем:

```bash
pgbackrest --stanza=db stanza-create
pgbackrest --stanza=db backup
pgbackrest --stanza=db info
```

Нужен path-style. Имена бакета в virtual-hosted виде не поддерживаются.

Исходники: [https://gitverse.ru/DirektorBani/DataSafeS3](https://gitverse.ru/DirektorBani/DataSafeS3).
