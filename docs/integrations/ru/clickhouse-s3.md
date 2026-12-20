**[English](../en/clickhouse-s3.md)** | Русский

# Диск ClickHouse S3

ClickHouse может хранить куски MergeTree на диске S3. DataSafeS3 должен отвечать на path-style PUT, GET, HEAD, Range GET, LIST, DELETE и составную загрузку.

## Бакет

Создайте `clickhouse`. Истечение lifecycle необязательно; не удаляйте объекты, на которые ещё ссылается ClickHouse.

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

Нужен path-style. Virtual-hosted URL (`bucket.host`) не поддерживается.

Исходники: [https://gitverse.ru/DirektorBani/DataSafeS3](https://gitverse.ru/DirektorBani/DataSafeS3).
