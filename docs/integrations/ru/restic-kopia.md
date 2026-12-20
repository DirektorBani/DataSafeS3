**[English](../en/restic-kopia.md)** | Русский

# restic и Kopia

Обе программы хранят адресуемые по содержимому блоки в S3. DataSafeS3 нужны path-style, SigV4, список объектов, составная загрузка и `DeleteObjects` для prune.

## Бакет

Создайте `backups` или используйте **Бакет неизменяемых копий** с **restic** или **Kopia**. Версионирование и Object Lock сохраняют точки восстановления, если prune вызван скомпрометированным ключом; сам prune restic по-прежнему удаляет объекты без действующего retention.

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

Если в лаборатории адрес HTTP, добавьте `--disable-tls`.

Исходники: [https://gitverse.ru/DirektorBani/DataSafeS3](https://gitverse.ru/DirektorBani/DataSafeS3).

Автоматическая проверка: `go test ./internal/api/s3/ -run 'TestS3ClientCompatibility|TestBackupWorkflowCompatibility'`.
