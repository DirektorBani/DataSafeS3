**[English](../en/governance-evidence.md)** | Русский

# Пакет доказательств (чеклист оператора)

Соберите **доказательства для оператора** к RFP / проверке ИБ: что хранится, кто что сделал и что сейчас защищает Object Lock.

Журнал activity — хеш-цепочка SHA-256 с подписанными контрольными точками. Одна кнопка в консоли, `POST /api/v1/evidence-pack` или `storage-cli evidence-pack` пишет zip, у которого `manifest.json` подписан ключом Ed25519 сервера.

## Предварительные условия

- Роль admin в консоли (или JWT Admin API / API-токен с областью admin)
- Контрольный бакет с Object Lock / retention (см. [неизменяемый бэкап](immutable-backup.md))
- По желанию: `STORAGE_ACTIVITY_RETENTION_DAYS` (по умолчанию **90**; `0` отключает GC старых строк activity)
- По желанию: `STORAGE_AUDIT_WORM_BUCKET`, чтобы контрольные точки копировались в бакет с Object Lock

## Чеклист (один рабочий день)

1. **Включите Lock** на контрольном бакете (консоль → бакет → Настройки или Admin `PUT /api/v1/settings/buckets/{name}`).
2. **Загрузите** тестовый объект; при необходимости задайте retention объекта через Admin API.
3. **Попробуйте удалить** — ожидайте HTTP 403 и строку Activity `object_delete_blocked` (Admin JSON delete **и** S3 SigV4 `DeleteObject`).
4. **Проверьте цепочку** — `storage-cli audit verify` или `GET /api/v1/audit/verify`.
5. **Состав хранения (CSV)** — Настройки бакета → *Состав хранения*, или:
   ```http
   POST /api/v1/inventory/jobs
   {"bucket":"backups","prefix":"prod/","format":"csv"}
   ```
   Затем `GET /api/v1/inventory/jobs/{id}/download`. Опционально `dest_bucket` / `dest_key` кладут тот же CSV объектом. `schedule` может быть `manual`, `daily` или `weekly`. Daily и weekly также сохраняют конфигурацию S3 Inventory и пишут Parquet или CSV и манифест в бакет назначения.
6. **Экспорт Activity** — Администрирование → Activity → Export CSV/JSON (те же фильтры, что в UI), или:
   ```http
   GET /api/v1/activity/export?format=csv&period=30d&bucket=backups
   ```
   Сам экспорт пишется как `activity_exported`.
7. **Подписанный пакет доказательств** — Activity → **Пакет доказательств**, или `POST /api/v1/evidence-pack`, или `storage-cli evidence-pack`.

В zip:

- `audit/activity.json` — экспорт activity с хеш-цепочкой
- `audit/checkpoints.json` — подписанные контрольные точки
- `inventory/snapshot.csv` — снимок состава бакета
- `lock/retention.json` — конфигурация Object Lock / retention
- `sbom/reference.json` — ссылка на SBOM (`https://gitverse.ru/DirektorBani/DataSafeS3/releases`)
- `manifest.json` и `manifest.sig` — SHA-256 каждого файла и подпись Ed25519

### Вспомогательный скрипт (Windows PowerShell)

```powershell
$BaseUrl = "http://127.0.0.1:9000"
$tok = (Invoke-RestMethod -Method POST "$BaseUrl/api/v1/admin/login" `
  -ContentType "application/json" -Body '{"username":"admin","password":"admin"}').token
.\scripts\collect-evidence-pack.ps1 -BaseUrl $BaseUrl -Token $tok -Bucket backups -Prefix "prod/" -Period 30d
```

Подписанный пакет в один шаг: `POST /api/v1/evidence-pack`. Скрипт PowerShell по-прежнему собирает папку из прежних endpoint экспорта.

## Столбцы CSV (inventory)

`bucket`, `key`, `size`, `last_modified`, `storage_class`, `version_id`, `object_lock_enabled`, `bucket_retention_days`, `retention_mode`, `retention_until`, `legal_hold`

Жёсткий потолок: **100 000** объектов на задание.

## Хранение журнала activity

Почасовой GC удаляет activity старше `STORAGE_ACTIVITY_RETENTION_DAYS` только после подписанной контрольной точки, покрывающей эти строки. По умолчанию 90 дней. Для долгого хранения вне узла сохраняйте экспорты или включите приёмник SIEM.

## См. также

- [Неизменяемый бэкап](immutable-backup.md)
- [Аудит / Activity](../../administrator-guide/ru/audit.md)
- ADR-0004 Inventory jobs
