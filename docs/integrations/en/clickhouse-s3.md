English | **[Русский](../ru/clickhouse-s3.md)**

# ClickHouse S3 disk

ClickHouse can place MergeTree parts on an S3 disk. DataSafeS3 must answer path-style PUT, GET, HEAD, Range GET, LIST, DELETE, and multipart upload.

## Bucket

Create `clickhouse`. Lifecycle expiration is optional; do not expire objects that ClickHouse still references.

## storage_configuration

```xml
<clickhouse>
  <storage_configuration>
    <disks>
      <s3_datasafe>
        <type>s3</type>
        <endpoint>https://datasafe.example.com/clickhouse/disk/</endpoint>
        <access_key_id>BACKUP_ACCESS_KEY</access_key_id>
        <secret_access_key>BACKUP_SECRET_KEY</secret_access_key>
        <region>us-east-1</region>
      </s3_datasafe>
    </disks>
    <policies>
      <s3_policy>
        <volumes>
          <main>
            <disk>s3_datasafe</disk>
          </main>
        </volumes>
      </s3_policy>
    </policies>
  </storage_configuration>
</clickhouse>
```

```sql
CREATE TABLE events (ts DateTime, msg String)
ENGINE = MergeTree
ORDER BY ts
SETTINGS storage_policy = 's3_policy';
```

Use the path-style endpoint. A virtual-hosted URL (`bucket.host`) is not supported.

Source: [https://gitverse.ru/DirektorBani/DataSafeS3](https://gitverse.ru/DirektorBani/DataSafeS3).
