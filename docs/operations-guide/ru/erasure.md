**[English](../en/erasure.md)** | Русский

# Production multi-node erasure coding

DataSafeS3 хранит байты объектов как шарды Рида–Соломона на дисках и узлах хранения. Пул задаётся на кластер. Схема production по умолчанию — **4+2**: четыре шарда данных и два шарда чётности. Пул остаётся доступным на запись и чтение при отказе любых двух дисков или узлов.

Это production-путь объектов. Старые раскладки `dev` (2+1 XOR) и `lab` (4+2 XOR) по-прежнему читаются, чтобы существующие лабораторные тома продолжали работать.

Исходники: [https://gitverse.ru/DirektorBani/DataSafeS3](https://gitverse.ru/DirektorBani/DataSafeS3)

## Схемы

| Раскладка | Данные | Чётность | Допустимые отказы | Кворум записи / чтения |
|-----------|--------|----------|-------------------|------------------------|
| `2+1` | 2 | 1 | 1 | 2 |
| `4+2` | 4 | 2 | 2 | 4 |
| `6+2` | 6 | 2 | 2 | 6 |
| `8+4` | 8 | 4 | 4 | 8 |
| `production` | 4 | 2 | 2 | 4 |

Задайте `STORAGE_ERASURE_LAYOUT` одним из этих имён. Любая пара `N+M` при `N>=1` и `M>=1` принимается и использует Рида–Соломона.

## Размещение и транспорт

`STORAGE_ERASURE_DATA_PATHS` перечисляет диски как `nodeID:/path`. Объект попадает в набор erasure по кольцу размещения (64 виртуальных узла на набор). Шард *i* лежит на диске *i* этого набора.

Если диск принадлежит другому узлу, координатор пишет и читает шард по HTTP. `STORAGE_ERASURE_PEERS` задаёт записи `nodeID=http://host:port` на `STORAGE_INTERNAL_ADDR`, не на публичный порт S3. Аутентификация — `STORAGE_ERASURE_PEER_TOKEN`. Необязательный mTLS: `STORAGE_ERASURE_TLS_CERT`, `STORAGE_ERASURE_TLS_KEY`, `STORAGE_ERASURE_TLS_CA`. Маршруты peer `/internal/erasure/v1/` обслуживаются только на внутреннем слушателе (по умолчанию `:9002`, если заданы erasure peers; в Helm-кластере — `:9001`).

Каждый шард обёрнут номером поколения и контрольной суммой SHA-256. Несовпадение суммы считается bit-rot: шард отбрасывается и восстанавливается из оставшегося кворума.

## Кворум, деградация, heal

- Кворум записи и кворум чтения равны числу шардов данных.
- Запись фиксируется только после кворума шардов и кворума копий метаданных. Новые шарды пишутся под именем поколения, затем фиксируются метаданные, затем шарды продвигаются. Неудачная запись оставляет предыдущее поколение.
- Чтение собирает объект из любых `data` целых шардов. Пропавшие или повреждённые шарды восстанавливаются. Фоновый heal и `storage-cli erasure heal` дописывают шарды, когда диски возвращаются.
- Монитор здоровья опрашивает диски и запускает heal после возврата диска или узла.

## Расширение и ребалансировка

Новый набор erasure добавляется без остановки:

```bash
storage-cli erasure expand --set-id set-1 --drives n7:/data/erasure,n8:/data/erasure,n9:/data/erasure,n10:/data/erasure,n11:/data/erasure,n12:/data/erasure
storage-cli erasure rebalance
storage-cli erasure status
```

Новые записи сразу следуют обновлённому кольцу. Существующие объекты остаются на исходном наборе, пока rebalance их не скопирует. Чтение использует набор из метаданных объекта, поэтому расширение не прерывает GET.

Admin API (JWT):

- `GET /api/v1/erasure/status`
- `POST /api/v1/erasure/heal`
- `POST /api/v1/erasure/rebalance`
- `POST /api/v1/erasure/expand`

## Переменные

| Переменная | По умолчанию | Описание |
|------------|--------------|----------|
| `STORAGE_OBJECT_BACKEND` | `fs` | `erasure` включает пул |
| `STORAGE_ERASURE_LAYOUT` | `dev` | `2+1`, `4+2`, `6+2`, `8+4`, `production` или legacy `dev` / `lab` |
| `STORAGE_ERASURE_DATA_PATHS` | — | Диски `node:/path` через запятую |
| `STORAGE_ERASURE_NODE_ID` | `STORAGE_NODE_ID` | Идентификатор этого процесса |
| `STORAGE_ERASURE_PEERS` | — | Конечные точки `node=url` |
| `STORAGE_ERASURE_PEER_TOKEN` | — | Общий токен shard RPC |
| `STORAGE_ERASURE_HEAL_INTERVAL` | `5m` | Интервал фонового heal |
| `STORAGE_ERASURE_POOL_ID` | `default` | Идентификатор пула |
| `STORAGE_ERASURE_POOL_FILE` | `$STORAGE_DATA_DIR/erasure-pool.json` | Сохранённая топология |

## Развёртывание

- Compose multi-node: `deploy/compose/docker-compose.erasure-multinode.yml` (шесть узлов, 4+2). URL peer используют `:9002` (`STORAGE_INTERNAL_ADDR`).
- Helm: `deploy/helm/datasafes3/values-erasure.yaml` (шесть pod, внутренний peer-порт 9001).
- Однопроцессные лабораторные тома по-прежнему работают с `deploy/compose/docker-compose.ha-erasure.yml`.

Страница консоли **Cluster** показывает схему, наборы, кворум, онлайн-диски и узлы, деградированные объекты и состояние heal/rebalance.

## Метрики

`datasafe_erasure_pool_healthy`, `datasafe_erasure_drives_online`, `datasafe_erasure_drives_offline`, `datasafe_erasure_nodes_online`, `datasafe_erasure_nodes_offline`, `datasafe_erasure_degraded_objects`, `datasafe_erasure_degraded_shard_sets`, `datasafe_erasure_heal_bytes_total`, `datasafe_erasure_heal_in_progress`, `datasafe_erasure_rebalance_progress`, `datasafe_erasure_bitrot_total`.

Дашборд Grafana: `deploy/docker/grafana/dashboards/datasafe-cluster.json`.

## Chaos-покрытие

`go test ./internal/storage/erasure/` включает отказ дисков до предела чётности, запись сверх кворума, параллельные чтение и запись во время отказа, heal после bit-rot, остановку и возврат узлов, расширение пула, rebalance и деградированный ввод-вывод 4+2 при blackhole или недоступных peer. Объекты сравниваются байт в байт.
