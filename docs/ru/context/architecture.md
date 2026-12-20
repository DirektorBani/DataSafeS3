**[English](../../en/context/architecture.md)** | Русский

# Architecture

**Датасейф S3** (DataSafeS3) is a single-node, S3-compatible object storage service (S3-compatible). Author: **Трачук Илья**. Go module: `github.com/DirektorBani/datasafe`.

## Single-node по умолчанию

Community Edition по умолчанию — **один процесс `storage-server`** на одном хосте. Опциональные паттерны HA (PostgreSQL leader lock, site replication, read-only standby, скрипты failover, Helm `values-ha.yaml`) покрывают метаданные и DR. Production multi-node erasure описан в [erasure](../../operations-guide/ru/erasure.md). См. также [масштабирование](../../operations-guide/ru/scaling.md) и [эталон 2-node](../../operations-guide/ru/reference-deployment-2node.md).

| Возможность | Статус в Community Edition |
|-------------|----------------------------|
| Single-node хранилище + консоль | **Реализовано** |
| PostgreSQL для метаданных (опционально) | **Реализовано** |
| Gateway-репликация во внешний S3 | **Реализовано** |
| Federation (реестр + S3 proxy) | **Частично (MVP)** — GetObject + ListObjectsV2 между зарегистрированными пирами |
| Teams admin API + консоль | **Реализовано** |
| Bearer token для metrics | **Реализовано** — `STORAGE_METRICS_TOKEN` |
| HA метаданных (реплики Postgres + failover) | **Частично** — ручной promote; маршрутизация list на read replica |
| HA v2 foundation | **Реализовано** — leader lock, site replication scripts |
| Read-only standby `storage-server` | **Реализовано** — `STORAGE_READ_ONLY`, `deploy/compose/docker-compose.ha.yml` |
| Erasure coding / multi-node | **Реализовано** — пулы Рида–Соломона, кворум, heal, расширение; см. [erasure](../../operations-guide/ru/erasure.md) |
| STS session tokens (scoped S3) | **Реализовано** — `POST /api/v1/sts/assume-role`; credentials привязаны к вызывающему пользователю; `X-Amz-Security-Token` в SigV4 |
| Уведомления о событиях | **Реализовано** — долговечный outbox для Admin API и событий объектов S3 SigV4, webhook консоли, уведомлений бакета и опционального NATS (`STORAGE_NATS_URL`, ack JetStream если stream покрывает субъект); см. [outbox](../../operations-guide/ru/event-outbox.md) |
| Целостность данных | **Реализовано** — SHA-256/CRC64NVME сохранённых байт, фоновый scrubber, необязательная проверка GET, автовосстановление из erasure или HA-реплики, подписанные отчёты бакета; см. [целостность данных](../../operations-guide/ru/data-integrity.md) |

## Components

```mermaid
flowchart TB
  clients["Browser / AWS CLI / DataSafeS3 CLI"]
  caddy["Caddy :8080 Reverse proxy"]
  console[web-console React UI]
  server["storage-server :9000"]
  subgraph internals [storage-server internals]
    s3[S3 XML API SigV4]
    admin[Admin JSON API JWT]
    health["/healthz /metrics"]
  end
  meta[(BoltDB metadata.db)]
  fs["FS backend objects/"]
  clients --> caddy
  caddy --> console
  caddy -->|/api/*| server
  clients -->|S3 :9000| server
  server --> s3 & admin & health
  server --> meta & fs
```

## storage-server (Go)

Entry: `cmd/storage-server/main.go`

| Package | Role |
|---------|------|
| `internal/api` | HTTP mux, admin JSON handlers, wires S3 + auth |
| `internal/api/s3` | S3 XML handlers (buckets, objects, multipart, copy) |
| `internal/storage` | Filesystem и object-backend abstractions |
| `internal/storage/erasure` | Lab erasure backend, heal worker, Reed-Solomon codec |
| `internal/metadata` | BoltDB/Postgres metadata: buckets, teams, keys, policies, lifecycle, HA/site-repl state |
| `internal/auth` | AWS SigV4 sign/verify, presign, JWT admin auth |
| `internal/policy` | Bucket policy evaluator (Allow subset) |
| `internal/observability` | Structured JSON logs, Prometheus metrics, metrics bearer auth |

### Data layout

Under `STORAGE_DATA_DIR` (default `/data` in Docker, `./data` locally):

- `metadata.db` -- BoltDB
- `objects/` -- object bytes on disk

### Two auth planes

1. **S3 API** -- AWS Signature Version 4 (access key + secret). Bootstrap key from env; additional keys via admin API/metadata.
2. **Admin API** (`/api/v1/*`) -- JWT from `POST /api/v1/admin/login`. All admin routes except `/api/v1/health` require `Authorization: Bearer <token>`.

### S3 vs admin split

- S3 handlers serve XML on `/` (path-style bucket/object routes)
- Admin handlers serve JSON on `/api/v1/*`
- Same process, single port (9000)

## Caddy reverse proxy

File: `deploy/docker/Caddyfile`

| Path | Upstream |
|------|----------|
| `/api/*` | storage-server:9000 |
| `/healthz`, `/metrics` | storage-server:9000 |
| everything else | Статика консоли из `DATASAFE_CONSOLE_IMAGE` (том `console-dist`) |

Консоль и API на одном origin `:8080`. Для Vite HMR: `docker compose --profile dev -f docker-compose.yml -f deploy/compose/docker-compose.dev.yml`.

## web-console

React + TypeScript SPA. **По умолчанию** Compose копирует production-сборку из `gitverse.ru/direktorbani/datasafe-console` в том (`deploy/compose/docker-compose.local-console.yml` вместо этого берёт `web/console/dist` с хоста). **Helm** копирует тот же образ init-контейнером. Профиль **`dev`** — Vite с hot reload (`deploy/compose/docker-compose.dev.yml`).

## Observability stack

- **Prometheus** scrapes storage-server metrics (config in `deploy/docker/prometheus.yml`)
- **Grafana** on port 3000 (default install, no custom dashboards in repo)

## CLI

`cmd/storage-cli` (DataSafeS3 CLI) — thin client over S3 API, configured via `DATASAFE_*` env vars (legacy alias `S3FORK_*`).

## Deployment notes

- **Single-node по умолчанию** — см. таблицу выше; multi-AZ HA не предполагается без [масштабирования](../../operations-guide/ru/scaling.md)
- Встроенный TLS/mTLS на storage-server (`STORAGE_TLS_*`, hot-reload, ACME, внутренний CA) или терминация на Caddy / Ingress. Наборы GOST — внешний профиль `deploy/gost-tls`.
- Path-style addressing required (`--endpoint-url https://host:9000`, если включён встроенный TLS)
- Смените `STORAGE_JWT_SECRET`, `STORAGE_SECRET_KEY` и пароль admin перед production; `STORAGE_STRICT_SECRETS=true` — отказ при дефолтах
