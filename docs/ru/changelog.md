# Что изменилось в 2.0.0

Полный журнал изменений на английском: [CHANGELOG.md](../../CHANGELOG.md). Ниже коротко, по-русски.

## 2.0.0 — 20.12.2026

Релиз **2.0.0**. Этот коммит git-тег не пушит. Образы не подписываются: подлинность проверяется по дайджесту, см. [security-policy.md](security-policy.md).

### Безопасность

- Go **1.26.12** (`go.mod`, Dockerfiles, CI) закрывает замечания net/http и mime/multipart в 1.26.10, включая `ParseMultipartForm` на пути PostObject. `github.com/andybalholm/brotli` — v1.2.7 (GO-2026-6888). `github.com/klauspost/compress` — v1.20.2 (GO-2026-6865). `golang.org/x/net` — v0.64.0 (GO-2026-7051).

### Добавлено

- **Жизненный цикл S3 и профили неизменяемого бэкапа.** Истечение нетекущих версий (`NewerNoncurrentVersions`), маркеры удаления, прерывание незавершённых multipart, переходы Hot/Warm/Cold, фильтры по префиксу, метке, `And` и размеру. Воркер работает на лидере кластера, учитывает Object Lock, поддерживает `STORAGE_LIFECYCLE_DRY_RUN` и метрики Prometheus. В консоли — редактор правил и мастер **бакета неизменяемого бэкапа**. Проверки и руководства для Veeam v12, pgBackRest, restic/Kopia и дисков ClickHouse S3.
- **Целостность данных.** PUT записывает SHA-256 и CRC64NVME сохранённых байт. Фоновый scrubber пересчитывает суммы. Проверка на GET включается для сервера или бакета. При расхождении сервер пробует восстановление erasure или копию HA; одиночная файловая копия помечается карантином. Admin API, `storage-cli scrub`, консоль (**Настройки → Целостность**), метрики `datasafe_scrub_*` и подписанные отчёты проверки бакета.
- **Журнал с защитой от подмены.** Строки Activity складываются в хеш-цепочку SHA-256 (`seq`, `prev_hash`, `hash`), включая CN и SAN клиентского сертификата mTLS. Есть подписанные контрольные точки Ed25519, копирование в WORM-бакет и `storage-cli audit verify`.
- **Приёмники SIEM.** Syslog RFC 5424 по TCP и TLS (необязательный mTLS), форматы `rfc5424`, CEF и LEEF. Настройка `STORAGE_SIEM_*` и **Настройки → Доставка событий**.
- **Подписанный пакет доказательств.** `POST /api/v1/evidence-pack`, кнопка **Пакет доказательств** и `storage-cli evidence-pack`.
- **Встроенный TLS и необязательный mTLS** на S3 API и необязательном слушателе консоли: TLS 1.2/1.3, горячая перезагрузка PEM, внутренний УЦ, ACME. `storage-cli tls init` выпускает или проверяет сертификаты. Профиль GOST-TLS — внешний прокси в `deploy/gost-tls`.
- **Репликация бакета S3.** `Put/Get/DeleteBucketReplication`, заголовок `x-amz-replication-status`, метрики RPO и `storage-cli replication diff|repair|failback`.
- **Virtual-hosted адресация, PostObject, плановая инвентаризация Parquet/CSV и S3 Select** по CSV, JSON и Parquet.
- **Production erasure coding.** Схемы Рида–Соломона `2+1`, `4+2`, `6+2` и `8+4`, кворум, heal, расширение и ребалансировка (`storage-cli erasure status|heal|rebalance|expand`).

### Изменено

- Миграции Postgres этого релиза: `031`–`035`.
- Scrubber восстанавливает объект production erasure, пересобирая шарды и записывая копию с совпадающей суммой.
- Пины установщиков, Compose, Helm и документации указывают на `v2.0.0`.

### Исправлено

- **Порт peer в multi-node erasure.** Compose `STORAGE_ERASURE_PEERS` указывает на внутренний слушатель `:9002`. Shard RPC остаются на `InternalHandler()`; публичный S3 mux больше не регистрирует `/internal/erasure/v1/`.
- **Деградированный ввод-вывод erasure.** У peer HTTP короткий таймаут соединения и заголовка ответа. Чтение возвращается после кворума шардов данных и отменяет оставшиеся запросы. Запись идёт параллельно и пропускает недавно недоступные узлы, поэтому 4+2 остаётся отзывчивым при отказе двух узлов.
- **Пути erasure в контейнере.** `docker-entrypoint.sh` снимает префикс `nodeID:` у `STORAGE_ERASURE_DATA_PATHS` перед `mkdir` и `chown`.
- **Ключи TLS в контейнере.** Entrypoint делает PEM доступными UID `65532` на записываемой точке монтирования либо завершается с подсказкой про владельца. `storage-cli tls init --owner 65532:65532` задаёт владельца и сохраняет режим ключа `0600`.
- **Проверка аудита на PostgreSQL.** Хеши Activity используют микросекундные метки времени, поэтому `storage-cli audit verify` и `GET /api/v1/audit/verify` совпадают с `TIMESTAMPTZ` после чтения.
- **Контрольные точки аудита на PostgreSQL.** Хеш и подпись Ed25519 контрольной точки используют микросекундный `created_at`, поэтому проверка проходит после `storage-cli audit checkpoint`.
- **Статус erasure после heal.** Heal и status ждут все диски, поэтому восстановленный пул 4+2 показывает `degraded_objects: 0` и `healthy: true`, когда недостающие шарды дописаны.
- В журнале 1.7.0 было указано подписание образов cosign. Образы не подписываются; проверка по дайджесту, как уже записано в 1.7.1.
- Ссылки roadmap и changelog на снятый `.github/workflows/publish-main.yml` ведут на `.gitverse/workflows/release.yaml`.
- DeleteObjects поставлен в **1.7.0**, не в 1.7.2.

## 1.7.2 — 31.10.2026

Поддерживающий релиз. На странице релиза GitVerse теперь лежат пакеты `.deb` и `.rpm` (в 1.7.1 были только их контрольные суммы).

### Исправлено

- **DeleteBucket** на файловом хранилище больше не отвечает «bucket not empty», если после удаления вложенных ключей остались только пустые каталоги.
- **Файлы релиза.** К релизу прикладываются `.deb` (amd64, arm64) и `.rpm` (x86_64, aarch64) рядом с `SHA256SUMS.txt`. Если GitVerse не принимает расширение, пакет прикладывается как `<файл>.tgz`; сумма в `SHA256SUMS.txt` относится к пакету внутри архива.

### Добавлено

- `deploy/docker/Dockerfile.trusted-os` для сборки на базовых образах Astra Linux и РЕД ОС; релиз собирает `datasafe-storage-server-astra` и `datasafe-storage-server-redos` (amd64).
- Доверие к `registry.red-soft.ru` через корневой сертификат Минцифры и промежуточный 2024 года (с CDN Госуслуг, закреплены по SHA-256 PEM-файлов).
- `tools/s3smoke -persist put|check` — проверка сохранности объектов после перезапуска.
- Режим `dry_run` в `.gitverse/workflows/release.yaml`: всё собирается, ничего не публикуется.

### Изменено

- Консоль: Vite 8 и Tailwind CSS 4.
- Релизы собираются только на GitVerse.

## 1.7.1 — 24.10.2026

Исправления по результатам аудита 1.7.0 и сборка релиза на GitVerse. Образы не подписываются (cosign не используется): подлинность проверяется по дайджесту, см. [security-policy.md](security-policy.md).

### Безопасность

- Go 1.26.10 (закрывает GO-2026-6809 в `crypto/x509`), `golang.org/x/crypto` v0.58.0, `go-ntlmssp` v0.1.1.
- Консоль: `zod`, `@hookform/resolvers`, `react-router-dom` обновлены; `npm audit --omit=dev` — 0 замечаний. Остаются замечания только к инструментам сборки (сервер разработки Vite/esbuild, Tailwind 3); в поставляемые файлы они не попадают, закрываются переходом на новые мажорные версии.
- `nats-server` остаётся в `go.mod` только для тестов и в бинарники релиза не входит.

### Исправлено

- **Образ arm64 в 1.7.0 содержал бинарник amd64** (в Dockerfile было жёстко `GOARCH=amd64`). Теперь каждая архитектура собирается со своим `GOARCH`.
- Консоль: переключатель языка только RU и EN (раньше показывал ещё DE и FR); форма входа больше не подставляет `admin` / `admin`; кнопка темы и профиль переведены; в мастере убран текст «external S3 S3».
- Мастер настройки: проверка S3 больше не падает с HeadBucket 404, пока нет корзины (например `dr-archive`).
- HA: резервный узел отвечает на запросы репликации объектов (`STORAGE_INTERNAL_ADDR` по умолчанию `:9002` при включённом HA); у резервных узлов есть токен Vault (оверлей `docker-compose.vault-ha.yml`).
- Compose: пути в `docker-compose.vault-kms.yml` больше не ведут в `../vault/...`.
- Grafana: на панели кластера нет красной строки `localhost:9000 down`, «Nodes configured» считает реальные узлы.
- Windows: `install.ps1` не падает с «property 'ldap' cannot be found»; `ensure-docker-pull-proxy.cmd` работает в русской Windows.
- Keycloak: `issuer` из discovery не сверяется с введённым адресом, подменяется только хост адресов; см. [integrations/ldap-keycloak-standalone.md](integrations/ldap-keycloak-standalone.md) (`KC_HOSTNAME`).

### Изменено

- Образы: Alpine 3.24, Node 24 для сборки консоли; в образ сервера не ставятся пакеты (healthcheck — busybox `wget`, `su-exec` — собственный статический бинарник). Образы по умолчанию и чарты Helm указывают на `gitverse.ru/direktorbani/...:v1.7.1`.
- Сборка и публикация релиза идут на GitVerse: [build.md](build.md).
- SBOM (CycloneDX) к каждому релизу, `THIRD_PARTY_LICENSES.md`, `Cargo.lock` настольного клиента.
- Поддержка: первый ответ на сообщение об уязвимости — 1 рабочий день (было 3); поддерживаются последний релиз и исправления безопасности для предыдущей минорной линии 12 месяцев; часы поддержки 9:00–21:00 МСК (UTC+3).

### Не проверено без работающего стенда

Сценарий PowerShell на Windows, `.cmd` в русской Windows, HA с Vault и отрисовка Grafana (проверены `docker compose config` и модульные тесты), поведение Keycloak с issuer, сквозные тесты Playwright.
