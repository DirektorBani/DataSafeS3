English | **[Русский](../../ru/context/architecture.md)**

# Architecture

**DataSafeS3** is a single-node, S3-compatible object storage service (S3-compatible). Author: **Ilya Trachuk**. Go module: `github.com/DirektorBani/datasafe`.

## Single-node by default

Community Edition ships as **one `storage-server` process** on one host by default. Optional HA patterns (PostgreSQL leader lock, site replication, read-only standby, failover scripts, Helm `values-ha.yaml`) cover metadata and DR. Production multi-node erasure coding is documented in [erasure](../../operations-guide/en/erasure.md). See also [scaling](../../operations-guide/en/scaling.md) and [2-node reference](../../operations-guide/en/reference-deployment-2node.md).

| Capability | Status in Community Edition |
|------------|---------------------------|
| Single-node storage + console | **Implemented** |
| PostgreSQL metadata (optional) | **Implemented** |
| Gateway replication to external S3 | **Implemented** |
| Federation (peer registry + S3 proxy) | **Partial (MVP)** — GetObject + ListObjectsV2 across registered peers |
| Teams admin API + console | **Implemented** |
| Metrics bearer token | **Implemented** — `STORAGE_METRICS_TOKEN` |
| HA metadata (Postgres replicas + failover scripts) | **Partial** — manual promote; read-replica list routing |
| HA v2 foundation | **Implemented** — leader lock, site replication scripts |
| Read-only `storage-server` standby | **Implemented** — `STORAGE_READ_ONLY`, `deploy/compose/docker-compose.ha.yml` |
| Erasure coding / multi-node storage | **Implemented** — configurable Reed-Solomon pools, quorum, heal, expand; see [erasure](../../operations-guide/en/erasure.md) |
| STS session tokens (scoped S3) | **Implemented** — `POST /api/v1/sts/assume-role`; credentials bound to calling user; `X-Amz-Security-Token` in SigV4 |
| Event notifications | **Implemented** — durable outbox for Admin API and S3 SigV4 object events, console webhooks, per-bucket notifications, and optional NATS (`STORAGE_NATS_URL`, JetStream ack when a stream covers the subject); see [event outbox](../../operations-guide/en/event-outbox.md) |
| Data integrity | **Implemented** — stored-byte SHA-256/CRC64NVME, background scrubber, optional GET verify, auto-heal from erasure or HA replica, signed bucket reports; see [data integrity](../../operations-guide/en/data-integrity.md) |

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
| `internal/storage` | Filesystem and object-backend abstractions |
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
| everything else | Console static files from `DATASAFE_CONSOLE_IMAGE` (volume `console-dist`) |

Console and API share origin on `:8080` so the UI uses relative `/api/v1` paths without CORS. For Vite HMR during UI development, use `docker compose --profile dev -f docker-compose.yml -f deploy/compose/docker-compose.dev.yml`.

## web-console

React + TypeScript SPA. **Default Compose** copies a production build from `gitverse.ru/direktorbani/datasafe-console` into a volume (`deploy/compose/docker-compose.local-console.yml` uses host `web/console/dist` instead). **Helm** copies the same image in an init container. The optional **`dev` Compose profile** runs Vite with hot reload via `deploy/compose/docker-compose.dev.yml`.

## Observability stack

- **Prometheus** scrapes storage-server metrics (config in `deploy/docker/prometheus.yml`)
- **Grafana** on port 3000 (default install, no custom dashboards in repo)

## CLI

`cmd/storage-cli` (DataSafeS3 CLI) — thin client over S3 API, configured via `DATASAFE_*` env vars (legacy alias `S3FORK_*`).

## Deployment notes

- **Single-node by default** — see table above; do not assume multi-AZ HA without reading [scaling](../../operations-guide/en/scaling.md)
- Native TLS/mTLS on storage-server (`STORAGE_TLS_*`, hot-reload, ACME, internal CA) or terminate at Caddy / Ingress. GOST suites use the external proxy profile in `deploy/gost-tls`.
- Path-style addressing required (`--endpoint-url https://host:9000` when native TLS is on)
- Rotate default `STORAGE_JWT_SECRET`, `STORAGE_SECRET_KEY`, and admin password before production; set `STORAGE_STRICT_SECRETS=true` to fail fast on defaults
