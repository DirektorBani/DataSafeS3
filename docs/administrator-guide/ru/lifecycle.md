**[English](../en/lifecycle.md)** | Русский

# Политики lifecycle

Автоматическое истечение, очистка нетекущих версий, переход класса хранения и отмена незавершённых составных загрузок.

## Поток

```mermaid
flowchart LR
  upload[Загрузка объекта]
  rules[Правила lifecycle в метаданных]
  job[Воркер лидера]
  action[Истечение / переход / отмена]
  upload --> rules
  rules --> job
  job --> action
```

## Настройка

Консоль: бакет → **Жизненный цикл**. Правило может сочетать:

- Фильтр: `Prefix`, `Tag`, `And`, `ObjectSizeGreaterThan`, `ObjectSizeLessThan`
- `Expiration` (`Days` или `Date`) и `ExpiredObjectDeleteMarker`
- `NoncurrentVersionExpiration`, включая `NewerNoncurrentVersions`
- `Transition` и `NoncurrentVersionTransition` в Warm (`STANDARD_IA`) или Cold (`GLACIER`)
- `AbortIncompleteMultipartUpload`

API S3: `PUT/GET /{bucket}?lifecycle`. Воркер выполняется на лидере кластера. `STORAGE_LIFECYCLE_DRY_RUN=true` пишет планируемые действия в журнал и ничего не меняет. Prometheus: `datasafe_lifecycle_sweeps_total`, `datasafe_lifecycle_actions_total`, `datasafe_lifecycle_errors_total`, `datasafe_lifecycle_skipped_locked_total`.

Object Lock и legal hold пропускают истечение защищённой версии.

## Связанное

- **Корзина** — удалённые объекты в `.datasafe-trash`
- **Блокировка объектов (Object Lock)** — юридическое удержание и срок хранения
- Мастер неизменяемых копий: [Veeam v12](../../integrations/ru/veeam-v12.md)

## Полное руководство

[Главная и бакеты](../../ru/user-guide/02-dashbord-i-bakety.md)
