**[English](../en/audit.md)** | Русский

# Аудит и журнал активности

![Activity](../../images/screenshots/ru/activity.png)

DataSafeS3 записывает административные и data-plane действия в журнал **Activity**. Каждая строка входит в хеш-цепочку SHA-256: у записи есть `seq`, `prev_hash` и `hash`. Добавление сериализуется, поэтому параллельные писатели не разветвляют цепочку.

## События

- CRUD пользователей/buckets/объектов
- Изменения настроек, входы
- Создание share links
- Триггеры репликации Gateway
- Создание контрольной точки и пакета доказательств (`audit_checkpoint`, `evidence_pack_created`)

## Защита от подмены

При первом запуске сервер создаёт ключ Ed25519 в `$STORAGE_DATA_DIR/audit-signing.ed25519`. Периодически пишется подписанная контрольная точка головы цепочки (`STORAGE_AUDIT_CHECKPOINT_INTERVAL`, по умолчанию `1h`; также каждые `STORAGE_AUDIT_CHECKPOINT_EVERY` записей, по умолчанию 500).

Если задан `STORAGE_AUDIT_WORM_BUCKET` или бакет в **Настройки администратора → Бакет WORM / Object Lock**, JSON контрольной точки сохраняется как `audit/checkpoints/<id>.json`. Включите Object Lock на этом бакете, если копии должны быть неизменяемыми.

GC хранения (`STORAGE_ACTIVITY_RETENTION_DAYS`) удаляет только строки, уже покрытые подписанной контрольной точкой. Проверка оставшегося суффикса использует эту точку как якорь.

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

`audit verify` показывает удаление (разрыв seq), вставку (повтор seq или id) и изменение (несовпадение хеша). Сломанная подпись контрольной точки тоже даёт ошибку.

## Консоль

**Администрирование → Activity** — фильтр по действию, пользователю, ресурсу; **Export CSV / JSON** скачивает отфильтрованный трейл (только admin). CSV содержит `seq`, `prev_hash` и `hash`. Сам экспорт пишется как `activity_exported`.

**Пакет доказательств** скачивает zip: цепочка activity, контрольные точки, снимок inventory, конфигурация Object Lock, ссылка на SBOM и подписанный `manifest.json`.

Смена Object Lock / retention и отказ удаления: `object_lock_changed`, `object_retention_set`, `versioning_changed`, `object_delete_blocked` (Admin JSON delete и S3 SigV4 `DeleteObject`).

## API

```http
GET /api/v1/activity?limit=100
GET /api/v1/activity/export?format=csv&period=30d&bucket=backups
POST /api/v1/evidence-pack
```

Состав хранения (CSV с полями Lock):

```http
POST /api/v1/inventory/jobs
GET  /api/v1/inventory/jobs/{id}
GET  /api/v1/inventory/jobs/{id}/download
```

Чеклист оператора: [Пакет доказательств](../../use-cases/ru/governance-evidence.md).

## Хранение activity

`STORAGE_ACTIVITY_RETENTION_DAYS` (по умолчанию 90; `0` — без purge). GC раз в час на Bolt и Postgres. Purge выполняется только после контрольной точки, покрывающей удаляемые строки.

## Доставка в SIEM

Встроенная доставка в SIEM отделена от приёмников прикладных логов. Настройка: **Настройки → Доставка событий → Встроенный приёмник SIEM**, либо переменные `STORAGE_SIEM_*`.

Транспорт — Syslog RFC 5424 по TCP или TLS, с необязательным mTLS. Форматы: `rfc5424`, `cef`, `leef` (MaxPatrol SIEM, KUMA, ELK, Splunk). Prometheus: `datasafe_siem_delivered_total`, `datasafe_siem_failed_total`, `datasafe_siem_retries_total`.

## Внешнее логирование

Дублирование JSON-логов в Syslog, Loki, Elasticsearch, Webhook — **Settings → External logging**.

См. [operations guide — мониторинг](../../operations-guide/ru/monitoring.md).
