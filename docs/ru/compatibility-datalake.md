# Совместимость с AI и data-lake

English: [compatibility-datalake.md](../compatibility-datalake.md).

DataSafeS3 обслуживает path-style и virtual-hosted URL S3, браузерную загрузку `POST`, плановую инвентаризацию в CSV или Apache Parquet и S3 Select по CSV, JSON и Parquet. Аналитические системы подключаются к тому же endpoint и тем же ключам, что и клиенты резервного копирования.

Исходный код: [https://gitverse.ru/DirektorBani/DataSafeS3](https://gitverse.ru/DirektorBani/DataSafeS3).

## Адресация

Задайте `STORAGE_S3_DOMAIN`, например `s3.example.com`. Тогда к бакету `photos` ведут оба адреса:

- Path-style: `https://s3.example.com/photos/a.jpg`
- Virtual-hosted: `https://photos.s3.example.com/a.jpg`

SigV4 учитывает заголовок `Host`, поэтому клиент подписывает тот же хост, который отправляет. Предподписанный virtual-hosted URL ставит бакет в хост, а ключ объекта — в путь.

Имена бакетов с точками (`my.bucket`) работают в path-style. Для virtual-hosted HTTPS нужен сертификат на `my.bucket.s3.example.com`. Одноуровневый wildcard `*.s3.example.com` такое имя не покрывает. Для бакетов с точками используйте path-style или выпустите сертификат на точный хост.

Имя `<bucket>.localhost` принимается без дополнительной настройки, чтобы локально проверить virtual-hosted запросы.

## DNS и TLS

1. Создайте wildcard DNS `*.s3.example.com` на обратный прокси.
2. Оставьте запись `s3.example.com` для path-style клиентов и консоли.
3. Выпустите сертификат на `s3.example.com` и `*.s3.example.com`.
4. Завершайте TLS на Caddy, другом прокси или Ingress чарта. Передавайте исходный `Host` на сервер хранения. Не переписывайте virtual-hosted хост на apex: проверка SigV4 не пройдёт.

Примеры production Compose: `deploy/compose/production/Caddyfile` и `Caddyfile.tls`. Helm-чарт записывает `storageServer.s3Domain` в `STORAGE_S3_DOMAIN` и может опубликовать `ingress.s3.wildcardHost`.

## Браузерный POST (PostObject)

Браузер может отправить `POST multipart/form-data` в бакет. В форме: `key`, `policy`, `x-amz-algorithm=AWS4-HMAC-SHA256`, `x-amz-credential`, `x-amz-date`, `x-amz-signature` и `file`. Политика — Base64 JSON с `expiration` и условиями (`eq`, `starts-with`, `content-length-range`, `bucket`, `key`). `success_action_status` принимает `200`, `201` или `204`. `success_action_redirect` возвращает HTTP 303.

## Инвентаризация

`PutBucketInventoryConfiguration`, `GetBucketInventoryConfiguration`, `ListBucketInventoryConfigurations` и `DeleteBucketInventoryConfiguration` сохраняют задания Daily или Weekly на бакете. Лидер пишет:

- `manifest.json` и `manifest.checksum`
- `inventory.csv` или `inventory.parquet`

Файлы Parquet читаются Spark, Trino и ClickHouse.

## S3 Select

`POST /{bucket}/{key}?select&select-type=2` принимает `SelectObjectContentRequest` и возвращает кадры `application/vnd.amazon.eventstream` (`Records`, `Stats`, `Progress`, `End`) с CRC32. SQL: `SELECT`, `FROM s3object`, `WHERE`, `LIMIT`, проекции, псевдонимы и агрегаты `COUNT`, `SUM`, `MIN`, `MAX`, `AVG`. Вход: CSV, JSON DOCUMENT, JSON LINES, Parquet. `CompressionType` `GZIP` принимается.

## ClickHouse

```sql
CREATE TABLE events
ENGINE = S3('https://s3.example.com/lake/events.parquet', 'ACCESS', 'SECRET', 'Parquet');

SELECT * FROM s3('https://s3.example.com/lake/events.csv', 'ACCESS', 'SECRET', 'CSVWithNames');
```

Используйте path-style, пока ClickHouse не настроен на virtual-hosted endpoint. Parquet инвентаризации подходит как источник таблицы `S3`.

S3 Select из ClickHouse необязателен: обычный путь — чтение объекта движком `S3`.

## Apache Spark

```python
spark.read.parquet("s3a://lake/events.parquet")
spark.read.option("header", True).csv("s3a://lake/events.csv")
```

Задайте `spark.hadoop.fs.s3a.endpoint` равным URL DataSafeS3, `spark.hadoop.fs.s3a.path.style.access=true`, пока нет virtual-hosted DNS, и пару ключей. Parquet инвентаризации в префиксе назначения — обычный набор Parquet.

## Trino

```properties
connector.name=hive
hive.s3.endpoint=https://s3.example.com
hive.s3.path-style-access=true
hive.s3.aws-access-key=ACCESS
hive.s3.aws-secret-key=SECRET
```

Создайте Hive-таблицу над Parquet инвентаризации или префиксом озера. `hive.s3.path-style-access=false` включайте только после wildcard DNS и `STORAGE_S3_DOMAIN`.

## MLflow

```bash
export MLFLOW_S3_ENDPOINT_URL=https://s3.example.com
export AWS_ACCESS_KEY_ID=ACCESS
export AWS_SECRET_ACCESS_KEY=SECRET
mlflow server --default-artifact-root s3://mlflow/artifacts
```

MLflow использует AWS SDK. Для своего endpoint по умолчанию нужен path-style. Список артефактов идёт через ListObjectsV2.

## DVC

```bash
dvc remote add -d lake s3://datasets/dvc
dvc remote modify lake endpointurl https://s3.example.com
```

DVC работает с теми же ключами S3. Оставляйте path-style (`endpointurl`), пока имя remote не стало virtual-hosted и не резолвится.
