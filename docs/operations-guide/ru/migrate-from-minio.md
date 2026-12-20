Русский | **[English](../en/migrate-from-minio.md)**

# Миграция с MinIO на DataSafeS3

Runbook для переноса объектов с **MinIO-совместимого** S3 endpoint на **DataSafeS3** Community Edition.

> **Честно:** это не drop-in замена бинарника и не заявление о 100% совместимости API MinIO. Байты объектов переносятся стандартными S3 sync-инструментами. `storage-cli migrate from-minio iam` переносит встроенных пользователей, группы и canned-политики. Секреты пользователей MinIO недоступны и не импортируются. Учётные записи LDAP и OIDC не импортируются: в отчёте это предупреждение и рекомендация настроить эти провайдеры на DataSafe.

Архитектура: [ADR 0001](../../architecture/adr/0001-migration-kit.md) · [ADR 0007](../../architecture/adr/0007-minio-s3-copier.md) · Чеклист: `internal/migrate`.

## Встроенное копирование

`storage-cli migrate from-minio` копирует бакеты по S3 API. rclone и чеклист ниже остаются ручным путём. IAM — отдельная команда ниже.

Порядок: бакет, versioning, конфигурация Object Lock, lifecycle и bucket policy. Lifecycle сохраняет фильтры по префиксу, метке и размеру, истечение текущих и нетекущих версий, переходы Hot/Warm/Cold, отмену незавершённых составных загрузок и удаление просроченных маркеров. Правило, которое сервер не может разобрать, не сохраняется, и прогон завершается с FAIL; правило не расширяется на весь бакет. Условие кроме `aws:SourceIp` и `aws:SecureTransport` отбрасывается и называется в отчёте. Версии и delete marker копируются в хронологическом порядке, поэтому marker остаётся между версиями. С версией копируются теги, user metadata, content-type, режим и дата retention и legal hold.

Состояние — JSONL в `--state` (по умолчанию `./.minio-migrate-state`), сброс после каждого объекта. Повтор пропускает версию, если она есть в файле, если метаданные цели `x-amz-meta-datasafe-source-version` совпадают с version id источника, или, без `--sse`, если совпали ETag и размер. Ctrl+C безопасен. Та же команда продолжает копирование. Одна версия источника не пишется дважды.

Ответ цели HTTP 503 `not cluster leader` повторяется с паузой. Несколько `--target` проверяются через `GET /healthz`; берётся узел с `is_leader: true`.

`--sse AES256` или `--sse aws:kms --kms-key …` уходит в PUT на цель. Исходный SSE-KMS читается через S3 API. Шифрование бакета источника не копируется. Пустая конфигурация источника не выключает шифрование, которое уже включено на бакете цели. `CreateBucket` бакета, который уже принадлежит вызывающему, отвечает HTTP 409 и не меняет этот бакет. Ключи можно передать флагами, переменными `SOURCE_ACCESS_KEY` / `SOURCE_SECRET_KEY` / `TARGET_ACCESS_KEY` / `TARGET_SECRET_KEY` или файлами `--source-secret-file` и `--target-secret-file`. Каталог отчёта (`--report`, по умолчанию `./minio-migrate-report`) содержит `summary.md`, `evidence.json` (`verdicts`: PASS или FAIL) и `evidence.zip`. Проверки: число объектов, байты, порядок delete marker, ETag (multipart ETag или single-part ETag, который не равен MD5 открытого текста, например SSE-KMS, сравнивается по SHA-256 скачанного объекта, в том числе когда нет `x-amz-meta-datasafe-source-version`), режим Object Lock, дата retention и legal hold, выборка SHA-256 (`--verify-sample` проверяет хотя бы один объект; `--verify-full` считает отсутствующий объект расхождением) и `encryption`. Вердикт `encryption` — FAIL, если у бакета цели было шифрование по умолчанию и оно пропало, или скопированный объект записан без `x-amz-server-side-encryption`. Бакет цели читается один раз. Последователь пересылает запись лидеру.

DataSafe отдаёт одну страницу `ListObjectVersions`. Копир запрашивает 100000 ключей. Страницы MinIO по 1000 читаются дальше.

```bash
storage-cli migrate from-minio \
  --source http://minio.example:9000 \
  --source-key "$SOURCE_ACCESS_KEY" \
  --source-secret "$SOURCE_SECRET_KEY" \
  --target http://datasafe.example:9000 \
  --target-key "$TARGET_ACCESS_KEY" \
  --target-secret "$TARGET_SECRET_KEY" \
  --buckets my-bucket \
  --verify-sample 10
```

**Настройки → Миграция** — мастер из трёх шагов: команда копирования объектов, команда IAM, затем локальный `evidence.json`. Учётные данные источника туда не отправляются и не сохраняются. Шифрование объектов на цели — [encryption.md](encryption.md).

## IAM

`storage-cli migrate from-minio iam` читает admin API MinIO (`/minio/admin/v3/`, те же вызовы, что у `mc admin`) ключами администратора источника. Группы читаются через `GET /groups` и `GET /group?group=`. Создаются пользователи DataSafe, teams и bucket policies. `--tenant` задаёт тенант. Бакет, которого ещё нет, называется в отчёте, и политика на него не пишется.

Импортированные права S3 равны правам MinIO или уже. Allow, который нельзя применить точно, отбрасывается и помечается WARN. Deny с условием, которое нельзя проверить, сохраняется без этого условия и запрещает всегда; отчёт это называет. `aws:SourceIp` и `aws:SecureTransport` остаются в операторе и проверяются. `aws:SourceIp` — это TCP-адрес того, кто подключился к DataSafe. За балансировщиком это адрес балансировщика, поэтому CIDR клиента не совпадает, а клиентский `X-Forwarded-For` игнорируется. `STORAGE_TRUSTED_PROXIES` — CIDR балансировщиков через запятую: только от них берётся клиент из `X-Forwarded-For`. Политика на все бакеты (`*`) не копируется. Service account со своей политикой не получает Allow родителя, которых в этой политике нет. Отключённый или уже просроченный service account ключ не получает. Будущий срок записывается в новый ключ. `GET /` (`s3:ListAllMyBuckets`) — HTTP 403 AccessDenied только когда ключ не владеет бакетом, не имеет гранта и ни одна политика не разрешает `s3:ListAllMyBuckets`. Владелец и обладатель гранта перечисляют эти бакеты и бакеты, которые политика делает видимыми для ключа, даже если другая политика называет ключ и не разрешает это действие. Администратор, оператор и корневой ключ перечисляют все бакеты. Импортированный ключ без своих бакетов, без гранта и без Allow `s3:ListAllMyBuckets` получает HTTP 403, как MinIO, а не пустой 200. Консоль берёт список через Admin API. Политика на бакет, которого на этом сервере нет, — WARN; этот бакет не проверяется, а вердикты policies и access остаются PASS, если существующие бакеты записаны и прошедшие проверки успешны. Импорт не записывает grants бакета, поэтому уже выданное право остаётся. Повторный запуск дополняет bucket policy и не удаляет уже записанные операторы. Действия, ресурсы и условия сортируются перед сравнением, поэтому тот же оператор не дописывается снова и повторный запуск оставляет политику байт в байт той же.

MinIO не отдаёт секрет пользователя, пригодный для этого импорта. Команда генерирует пароль и ключ доступа и пишет их в `--keys-file` (по умолчанию `./minio-iam-keys.json`). Режим файла 0600. В Windows команда ставит ACL только для владельца и пишет WARN, если ACL поставить нельзя. Повторный запуск сохраняет секреты, которые уже лежат в файле, и дописывает недостающие ключи; файл не заменяется пустыми паролями. `--keep-access-keys FILE` берёт `username`, `access_key` и `secret_key` из файла оператора. Секрет service account недоступен: отчёт так и говорит, и для включённого непросроченного аккаунта родительскому пользователю выпускается новый ключ. Пользователи LDAP и OIDC — только WARN: эти провайдеры настраиваются на DataSafe отдельно. Политика группы разворачивается на ключи участников только пока группа включена, потому что у bucket policy DataSafe нет principal группы. Участник отключённой группы на MinIO не получает ни одного разрешения, включая собственную политику пользователя. Импорт отбрасывает эти Allow и записывает безусловный Deny на каждый именованный бакет. Если такой Deny некуда прикрепить, ключ пользователю не выдаётся и в отчёте WARN. Это предупреждение не валит импорт. Отчёт называет статус каждой группы и применена ли её политика, а также отключение, срок и сужение inline-политики каждого service account.

Несколько `--target` проверяются через `GET /healthz`. Запись с HTTP 503 `not cluster leader` и цель, которая перестала отвечать, повторяются. Команда проверяет каждый `--target` через `GET /healthz` и продолжает на новом лидере. Каждый ключ пишется в файл ключей сразу после выпуска. Allow `ListBucket` с `aws:SourceIp` проверяется с этого хоста; HTTP 403 — это PASS, если хост вне условия. Вход на цель — `--target-admin-user` и `--target-admin-password` (или `TARGET_ADMIN_USER` / `TARGET_ADMIN_PASSWORD`). Каталог отчёта (`--report`, по умолчанию `./minio-iam-report`) содержит `summary.md` и `evidence.json`. Вердикты: users, groups, policies, access. Access — подписанный `ListBucket` новым ключом.

```bash
storage-cli migrate from-minio iam \
  --source http://minio.example:9000 \
  --source-key "$SOURCE_ACCESS_KEY" \
  --source-secret "$SOURCE_SECRET_KEY" \
  --target http://datasafe.example:9000 \
  --target-admin-user "$TARGET_ADMIN_USER" \
  --target-admin-password "$TARGET_ADMIN_PASSWORD" \
  --keys-file ./minio-iam-keys.json \
  --report ./minio-iam-report
```

---

## 1. Когда использовать

| Сценарий | Подход |
|----------|--------|
| Есть бакеты MinIO с данными | **Параллельный cutover** (рекомендуется) |
| Временный гибрид | Опционально [Gateway](../../ru/context/gateway.md) |
| Пустой target / greenfield | Sync не нужен — только бакеты и ключи |

## 2. Предварительные условия

- DataSafeS3 запущен; `GET /healthz` OK
- Для production рекомендуется **PostgreSQL** ([первый запуск](../../getting-started/ru/first-run.md))
- Сеть: хост оператора достучится до MinIO (source) и DataSafe (target)
- Инструменты: [rclone](https://rclone.org/) **или** AWS CLI v2
- На DataSafe: бакеты созданы, S3-ключи выданы (Admin → Keys)

## 3. Что переносится / что нет

| Переносится через S3 sync | Не переносится автоматически |
|---------------------------|------------------------------|
| Байты объектов | IAM users / groups MinIO |
| Обычные user-metadata заголовки S3 PUT | Policy JSON MinIO as-is (нужен remap principals) |
| Завершённые multipart (как финальные объекты) | Конфиг сервера MinIO, закладки консоли |
| | Object Lock / versioning **конфиг сервера** — включите заново на DataSafe |

## 4. Таблица соответствия

| MinIO | DataSafeS3 |
|-------|------------|
| Access Key / Secret | S3 access keys (Admin → Keys) |
| Bucket | Bucket (лучше то же имя) |
| Bucket policy JSON | Bucket policy UI / JSON (remap principals) |
| Users / groups | Users + [Teams](../../administrator-guide/ru/teams.md) + Tenants |
| Server-side replication | [Gateway](../../administrator-guide/ru/replication.md) или [Trusted clusters](./trusted-clusters.md) |
| Console | Веб-консоль DataSafe |

## 5. Конфигурация rclone

```ini
[minio]
type = s3
provider = Minio
env_auth = false
access_key_id = SOURCE_ACCESS_KEY
secret_access_key = SOURCE_SECRET_KEY
endpoint = http://minio.example.com:9000
acl = private

[datasafe]
type = s3
provider = Other
env_auth = false
access_key_id = DATASAFE_ACCESS_KEY
secret_access_key = DATASAFE_SECRET_KEY
endpoint = http://datasafe.example.com:9000
acl = private
force_path_style = true
```

Пример файла: [examples/rclone-minio-to-datasafe.conf](../en/examples/rclone-minio-to-datasafe.conf).

### Sync

```bash
rclone sync minio:my-bucket datasafe:my-bucket --checksum --progress
```

Повторите для каждого бакета. Сверка объёма: `rclone size minio:my-bucket` vs `rclone size datasafe:my-bucket`.

## 6. Альтернатива aws-cli

```bash
aws --endpoint-url http://minio.example.com:9000 s3 sync s3://my-bucket /tmp/my-bucket
aws --endpoint-url http://datasafe.example.com:9000 s3 sync /tmp/my-bucket s3://my-bucket
```

## 7. Чеклист cutover

Печать:

```bash
go run ./cmd/storage-cli migrate checklist minio
```

Тот же текст: `internal/migrate.ChecklistMarkdown()`:

1. Заморозить запись на MinIO (окно обслуживания)
2. Финальный `rclone sync … --checksum`
3. Smoke: `pwsh -File scripts/migrate/minio-cutover-smoke.ps1` — см. [scripts/migrate/README.md](../../../scripts/migrate/README.md)
4. Переключить приложения / DNS на endpoint DataSafe
5. Разморозить запись **только** на DataSafe
6. Держать MinIO read-only для rollback (например 7–14 дней)
7. Не удалять source до PASS smoke и стабильной работы приложений

## 8. Проверка (smoke)

```powershell
pwsh -File scripts/migrate/minio-cutover-smoke.ps1 -DryRun `
  -SourceEndpoint http://minio:9000 -DestEndpoint http://127.0.0.1:9000 -Bucket my-bucket

$env:SOURCE_SECRET = "…"
$env:DEST_SECRET = "…"
pwsh -File scripts/migrate/minio-cutover-smoke.ps1 `
  -SourceEndpoint http://minio:9000 -SourceKey AKIA… `
  -DestEndpoint http://127.0.0.1:9000 -DestKey datasafe `
  -Bucket my-bucket -SampleSize 20
```

## 9. После cutover

- Снова включите **Object Lock** / **versioning** на бакетах DataSafe, если нужны immutable backup — следуйте [immutable backup](../../use-cases/ru/immutable-backup.md) ([ADR 0003](../../architecture/adr/0003-immutable-backup-path.md)).
- LDAP/OIDC — [onboarding](../../getting-started/ru/onboarding.md).
- Off-site: [Gateway](../../administrator-guide/ru/replication.md).

## 10. Rollback

1. Остановить запись в DataSafe.
2. Вернуть приложения на endpoint MinIO.
3. Копия на DataSafe считается устаревшей до нового sync.

## 11. FAQ

**Можно ли автоматически импортировать пользователей MinIO?**  
`storage-cli migrate from-minio iam` переносит встроенных пользователей, группы и canned-политики. Секреты MinIO не копируются. LDAP и OIDC — предупреждения. Мастер в консоли только печатает команду.

**Нужен ли Gateway?**  
Нет. Предпочтителен параллельный sync + cutover.

**Trusted clusters?**  
Когда **оба** сайта — DataSafeS3 — [trusted-clusters.md](./trusted-clusters.md). Для MinIO как source используйте этот гайд (rclone/aws).

## 12. AIStor Free

MinIO OSS (AGPLv3) больше не сопровождается. Текущий продукт — AIStor. Что входит в Free и что он отклоняет, написано у вендора, не в кратком пересказе: [licenses](https://docs.min.io/aistor/operations/licenses/) и [pricing](https://www.min.io/pricing). На странице лицензий шифрование на диске и репликация указаны только для Enterprise Lite и Enterprise. То же сравнение для шифрования объектов — в [encryption.md](encryption.md#aistor-free).
