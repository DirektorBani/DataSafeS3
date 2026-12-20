English | **[Русский](../ru/erasure.md)**

# Production multi-node erasure coding

DataSafeS3 stores object bytes as Reed-Solomon shards across drives and storage nodes. A pool is configured per cluster. The default production scheme is **4+2**: four data shards and two parity shards. The pool stays writable and readable while any two drives or nodes are down.

This is the production object path. The older `dev` (2+1 XOR) and `lab` (4+2 XOR) layouts remain readable so existing lab volumes keep working.

Source: [https://gitverse.ru/DirektorBani/DataSafeS3](https://gitverse.ru/DirektorBani/DataSafeS3)

## Schemes

| Layout | Data | Parity | Failures tolerated | Write / read quorum |
|--------|------|--------|--------------------|---------------------|
| `2+1` | 2 | 1 | 1 | 2 |
| `4+2` | 4 | 2 | 2 | 4 |
| `6+2` | 6 | 2 | 2 | 6 |
| `8+4` | 8 | 4 | 4 | 8 |
| `production` | 4 | 2 | 2 | 4 |

Set `STORAGE_ERASURE_LAYOUT` to one of those names. Any `N+M` pair with `N>=1` and `M>=1` is accepted and uses Reed-Solomon.

## Placement and transport

`STORAGE_ERASURE_DATA_PATHS` lists every drive as `nodeID:/path`. Objects hash onto an erasure set with a placement ring (64 virtual nodes per set). Shard *i* of an object lives on drive *i* of that set.

When the drive belongs to another node, the coordinator writes and reads the shard over HTTP. Set `STORAGE_ERASURE_PEERS` to `nodeID=http://host:port` entries that point at `STORAGE_INTERNAL_ADDR`, not the public S3 port. Authenticate with `STORAGE_ERASURE_PEER_TOKEN`. Optional mTLS uses `STORAGE_ERASURE_TLS_CERT`, `STORAGE_ERASURE_TLS_KEY`, and `STORAGE_ERASURE_TLS_CA`. Peer routes `/internal/erasure/v1/` are served only on the internal listener (`:9002` by default when erasure peers are configured; Helm cluster uses `:9001`).

Each shard is wrapped with a generation number and a SHA-256 checksum. A checksum mismatch is treated as bit-rot: the shard is discarded and reconstructed from the remaining quorum.

## Quorum, degraded mode, heal

- Write quorum and read quorum equal the data-shard count.
- A write commits only after quorum shard files and quorum metadata copies succeed. New shards are written under a generation name, then metadata is committed, then shards are promoted. A failed write leaves the previous generation intact.
- Reads reconstruct from any `data` valid shards. Missing or corrupt shards trigger reconstruction. The heal worker and `storage-cli erasure heal` rewrite missing shards when drives return.
- A health monitor pings drives and starts heal after a drive or node comes back.

## Expansion and rebalance

Add a new erasure set without downtime:

```bash
storage-cli erasure expand --set-id set-1 --drives n7:/data/erasure,n8:/data/erasure,n9:/data/erasure,n10:/data/erasure,n11:/data/erasure,n12:/data/erasure
storage-cli erasure rebalance
storage-cli erasure status
```

New writes follow the updated ring immediately. Existing objects stay on their original set until rebalance copies them. Reads use the set recorded in object metadata, so expansion does not interrupt GET.

Admin API (JWT):

- `GET /api/v1/erasure/status`
- `POST /api/v1/erasure/heal`
- `POST /api/v1/erasure/rebalance`
- `POST /api/v1/erasure/expand`

## Environment

| Variable | Default | Description |
|----------|---------|-------------|
| `STORAGE_OBJECT_BACKEND` | `fs` | Set `erasure` to enable the pool |
| `STORAGE_ERASURE_LAYOUT` | `dev` | `2+1`, `4+2`, `6+2`, `8+4`, `production`, or legacy `dev` / `lab` |
| `STORAGE_ERASURE_DATA_PATHS` | — | Comma-separated `node:/path` drives |
| `STORAGE_ERASURE_NODE_ID` | `STORAGE_NODE_ID` | This process's node id |
| `STORAGE_ERASURE_PEERS` | — | `node=url` peer endpoints |
| `STORAGE_ERASURE_PEER_TOKEN` | — | Shared token for shard RPCs |
| `STORAGE_ERASURE_HEAL_INTERVAL` | `5m` | Background heal interval |
| `STORAGE_ERASURE_POOL_ID` | `default` | Pool identifier |
| `STORAGE_ERASURE_POOL_FILE` | `$STORAGE_DATA_DIR/erasure-pool.json` | Persisted topology |

## Deployment

- Compose multi-node: `deploy/compose/docker-compose.erasure-multinode.yml` (six nodes, 4+2). Peer URLs use `:9002` (`STORAGE_INTERNAL_ADDR`).
- Helm: `deploy/helm/datasafes3/values-erasure.yaml` (six pods, internal peer port 9001).
- Single-process lab volumes still work with `deploy/compose/docker-compose.ha-erasure.yml`.

The console **Cluster** page shows scheme, sets, quorum, online drives and nodes, degraded objects, and heal/rebalance state.

## Metrics

`datasafe_erasure_pool_healthy`, `datasafe_erasure_drives_online`, `datasafe_erasure_drives_offline`, `datasafe_erasure_nodes_online`, `datasafe_erasure_nodes_offline`, `datasafe_erasure_degraded_objects`, `datasafe_erasure_degraded_shard_sets`, `datasafe_erasure_heal_bytes_total`, `datasafe_erasure_heal_in_progress`, `datasafe_erasure_rebalance_progress`, `datasafe_erasure_bitrot_total`.

Grafana dashboard: `deploy/docker/grafana/dashboards/datasafe-cluster.json`.

## Chaos coverage

`go test ./internal/storage/erasure/` includes drive loss up to the parity limit, writes beyond quorum, concurrent reads and writes during failure, bit-rot heal, multi-node kill and recovery, pool expansion, rebalance, and degraded 4+2 I/O against blackhole or unreachable peers. Objects are compared byte-for-byte.
