# AI and data-lake compatibility

По-русски: [ru/compatibility-datalake.md](ru/compatibility-datalake.md).

DataSafeS3 serves path-style and virtual-hosted S3 URLs, browser `POST` uploads, scheduled inventory in CSV or Apache Parquet, and S3 Select over CSV, JSON, and Parquet. Point analytics tools at the same endpoint and keys you already use for backup clients.

Source: [https://gitverse.ru/DirektorBani/DataSafeS3](https://gitverse.ru/DirektorBani/DataSafeS3).

## Addressing

Set `STORAGE_S3_DOMAIN` to the base domain, for example `s3.example.com`. Then both of these reach bucket `photos`:

- Path-style: `https://s3.example.com/photos/a.jpg`
- Virtual-hosted: `https://photos.s3.example.com/a.jpg`

SigV4 uses the `Host` header, so the client must sign the same host it sends. Presigned virtual-hosted URLs put the bucket in the host and the object key in the path.

Bucket names that contain dots (`my.bucket`) work in path-style. Virtual-hosted HTTPS for those names needs a certificate that covers `my.bucket.s3.example.com`. A single-label wildcard (`*.s3.example.com`) does not. Prefer path-style for dotted bucket names, or issue a certificate that lists the exact host.

`<bucket>.localhost` is accepted without extra configuration so a local process can be tested with virtual-hosted requests.

## DNS and TLS

1. Create a wildcard DNS record `*.s3.example.com` that points at the reverse proxy.
2. Keep an apex or `s3.example.com` record for path-style clients and the console host.
3. Issue a certificate for `s3.example.com` and `*.s3.example.com`.
4. Terminate TLS on Caddy, another proxy, or the Helm Ingress. Forward the original `Host` header to the storage server. Do not rewrite virtual-hosted hosts to the apex name: SigV4 would fail.

Production Compose examples live in `deploy/compose/production/Caddyfile` and `Caddyfile.tls`. The Helm chart reads `storageServer.s3Domain` into `STORAGE_S3_DOMAIN` and can publish `ingress.s3.wildcardHost`.

## Browser POST (PostObject)

A browser can `POST multipart/form-data` to the bucket. The form carries `key`, `policy`, `x-amz-algorithm=AWS4-HMAC-SHA256`, `x-amz-credential`, `x-amz-date`, `x-amz-signature`, and `file`. The policy is Base64 JSON with `expiration` and conditions (`eq`, `starts-with`, `content-length-range`, `bucket`, `key`). `success_action_status` may be `200`, `201`, or `204`. `success_action_redirect` returns HTTP 303.

## Inventory

`PutBucketInventoryConfiguration`, `GetBucketInventoryConfiguration`, `ListBucketInventoryConfigurations`, and `DeleteBucketInventoryConfiguration` store Daily or Weekly jobs on the bucket. The leader writes:

- `manifest.json` and `manifest.checksum`
- `inventory.csv` or `inventory.parquet`

Parquet files are standard Apache Parquet and can be read by Spark, Trino, and ClickHouse.

## S3 Select

`POST /{bucket}/{key}?select&select-type=2` accepts a `SelectObjectContentRequest` and returns `application/vnd.amazon.eventstream` frames (`Records`, `Stats`, `Progress`, `End`) with CRC32. Supported SQL is `SELECT`, `FROM s3object`, `WHERE`, `LIMIT`, projections, aliases, and aggregates `COUNT`, `SUM`, `MIN`, `MAX`, `AVG`. Input formats: CSV, JSON DOCUMENT, JSON LINES, Parquet. `CompressionType` `GZIP` is accepted.

## ClickHouse

```sql
CREATE TABLE events
ENGINE = S3('https://s3.example.com/lake/events.parquet', 'ACCESS', 'SECRET', 'Parquet');

SELECT * FROM s3('https://s3.example.com/lake/events.csv', 'ACCESS', 'SECRET', 'CSVWithNames');
```

Use path-style unless ClickHouse is configured with a virtual-hosted endpoint. Inventory Parquet files work as `S3` table sources.

S3 Select from ClickHouse is optional; reading the object with the `S3` engine is the usual path.

## Apache Spark

```python
spark.read.parquet("s3a://lake/events.parquet")
spark.read.option("header", True).csv("s3a://lake/events.csv")
```

Set `spark.hadoop.fs.s3a.endpoint` to the DataSafeS3 URL, `spark.hadoop.fs.s3a.path.style.access=true` unless virtual-hosted DNS is in place, and the access key pair. Inventory output under the destination prefix is a normal Parquet dataset.

## Trino

```properties
connector.name=hive
hive.s3.endpoint=https://s3.example.com
hive.s3.path-style-access=true
hive.s3.aws-access-key=ACCESS
hive.s3.aws-secret-key=SECRET
```

Create a Hive table over the Parquet inventory or lake prefix. Set `hive.s3.path-style-access=false` only after wildcard DNS and `STORAGE_S3_DOMAIN` are configured.

## MLflow

```bash
export MLFLOW_S3_ENDPOINT_URL=https://s3.example.com
export AWS_ACCESS_KEY_ID=ACCESS
export AWS_SECRET_ACCESS_KEY=SECRET
mlflow server --default-artifact-root s3://mlflow/artifacts
```

MLflow uses the AWS SDK. Path-style is the default against a custom endpoint. Artifact listing works with ListObjectsV2.

## DVC

```bash
dvc remote add -d lake s3://datasets/dvc
dvc remote modify lake endpointurl https://s3.example.com
```

DVC talks S3 with the same keys. Keep path-style (`endpointurl`) unless the remote host is a virtual-hosted name that resolves.
