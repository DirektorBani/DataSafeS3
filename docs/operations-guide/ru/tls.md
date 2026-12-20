**[English](../en/tls.md)** | Русский

# Встроенный TLS и mTLS

Для production TLS нужно завершать. Это может сделать сам `storage-server` или обратный прокси (Caddy, Ingress, nginx). HTTP во внутренней сети по-прежнему поддерживается.

Встроенный TLS — это Go `crypto/tls`: TLS 1.2 и 1.3, ECDHE AES-GCM и ChaCha20-Poly1305. Наборы GOST — отдельный профиль прокси, см. [gost-tls.md](gost-tls.md).

Исходный код: [https://gitverse.ru/DirektorBani/DataSafeS3](https://gitverse.ru/DirektorBani/DataSafeS3)

## Режимы

| Режим | Откуда сертификат | Перезагрузка |
|------|-------------------|--------------|
| `pem` | `STORAGE_TLS_CERT_FILE` и `STORAGE_TLS_KEY_FILE` | Смена файла или `SIGHUP`, слушатель не закрывается |
| `internal-ca` | Тот же `internal/cluster/pki`, что и у доверенных кластеров | Перевыпуск до истечения, затем hot-reload |
| `self-signed` | Процесс пишет самоподписанный сертификат в `STORAGE_TLS_CERT_DIR` | Как у internal-ca |
| `acme` | Let's Encrypt или `STORAGE_TLS_ACME_DIRECTORY_URL` для step-ca / Vault PKI | Кэш autocert |

TLS включается при `STORAGE_TLS_ENABLED=true`, при заданных файлах сертификата и ключа или при `STORAGE_TLS_MODE`. Пустые значения оставляют HTTP для прокси.

## Быстрый старт

```bash
storage-cli tls init --mode internal-ca --hosts s3.example.com,127.0.0.1 \
  --out-dir /var/lib/datasafes3/tls --ca-dir /var/lib/datasafes3/cluster-certs \
  --env-file /etc/datasafes3/datasafes3.env
# затем перезапуск или SIGHUP процессу storage-server
curl --cacert /var/lib/datasafes3/cluster-certs/ca.pem https://s3.example.com:9000/healthz
```

`storage-cli tls init --mode pem --cert fullchain.pem --key privkey.pem --hosts s3.example.com` проверяет пару, права ключа (`0600`), сроки и SAN и печатает чеклист.

Официальный контейнер стартует от root и затем переходит на UID `65532`. Закрытые ключи остаются с режимом `0600`, поэтому владелец должен быть `65532:65532`. `storage-cli tls init --owner 65532:65532` записывает такого владельца. Если файлы уже лежат на доступной для записи точке монтирования, `docker-entrypoint.sh` исправляет владельца до `su-exec`. Если точка только для чтения и UID `65532` не может прочитать ключ, запуск завершается с явной ошибкой.

## Переменные

| Переменная | По умолчанию | Смысл |
|----------|---------|---------|
| `STORAGE_TLS_ENABLED` | false | Принудительно включить TLS |
| `STORAGE_TLS_MODE` | выводится | `pem`, `internal-ca`, `self-signed`, `acme` |
| `STORAGE_TLS_CERT_FILE` / `STORAGE_TLS_KEY_FILE` | | PEM сертификата (или цепочки) и ключа |
| `STORAGE_TLS_CERT_DIR` | `$STORAGE_DATA_DIR/tls` | Выпущенные сертификаты |
| `STORAGE_TLS_HOSTS` | localhost | DNS-имена и IP для выпуска |
| `STORAGE_TLS_MIN_VERSION` | `1.2` | `1.2` или `1.3` |
| `STORAGE_TLS_CLIENT_AUTH` | `none` | `request`, `require`, `verify-if-given`, `require-and-verify` |
| `STORAGE_TLS_CLIENT_CA_FILE` | | PEM пул клиентских CA. internal-ca может взять CA кластера |
| `STORAGE_TLS_INTERNAL_CA_DIR` | каталог сертификатов кластера | Каталог PKI |
| `STORAGE_TLS_ACME_EMAIL` | | Контакт ACME |
| `STORAGE_TLS_ACME_DOMAINS` | | Имена через запятую |
| `STORAGE_TLS_ACME_DIRECTORY_URL` | Let's Encrypt | Свой ACME directory |
| `STORAGE_TLS_ACME_CACHE_DIR` | `$STORAGE_TLS_CERT_DIR/acme` | Кэш учётки и сертификатов |
| `STORAGE_TLS_ACME_HTTP_ADDR` | `:80` | Слушатель HTTP-01. `off` — только TLS-ALPN-01 |
| `STORAGE_CONSOLE_ADDR` | пусто | Второй слушатель консоли и admin API |
| `STORAGE_CONSOLE_DIR` | пусто | Статика консоли для этого слушателя |
| `STORAGE_CONSOLE_TLS` | как у API | TLS на слушателе консоли |

## Горячая перезагрузка

Замена PEM или `SIGHUP` подхватывает новый сертификат для новых handshake. TCP-слушатель не закрывается. Ошибка чтения файла пишется в лог, прежний сертификат остаётся.

Отправьте процессу `SIGHUP` (`kill -HUP <pid>`). Если watcher файлов работает, достаточно заменить PEM.

## mTLS

Задайте `STORAGE_TLS_CLIENT_AUTH=require-and-verify` и клиентский CA. CN и SAN проверенного клиентского сертификата попадают в контекст запроса, в журнал запросов и в аудит (`client_cert_cn`, `client_cert_san`).

## Консоль и admin

S3 API и admin API слушают `STORAGE_ADDR`. `STORAGE_CONSOLE_ADDR=:8080` открывает второй слушатель. Если `STORAGE_CONSOLE_DIR` указывает на `dist` консоли, слушатель отдаёт SPA и проксирует `/api` и `/healthz`. TLS на нём задаёт `STORAGE_CONSOLE_TLS`.

Caddy и Ingress остаются допустимыми. Если публичный TLS на прокси, API лучше слушать на localhost.

## ACME

HTTP-01 требует доступный порт 80 на ACME-именах. TLS-ALPN-01 работает на TLS-слушателе (`acme-tls/1`). Для внутреннего CA укажите его ACME directory в `STORAGE_TLS_ACME_DIRECTORY_URL`.

## Статус в консоли

Администратор видит режим TLS, версию, mTLS, срок и hot-reload в **Настройки → Состояние безопасности**. Тот же объект — поле `tls` в `GET /api/v1/settings/security-status`.

## Обратный прокси

Если TLS уже завершает прокси, встроенный TLS не включайте и задайте `STORAGE_TRUSTED_PROXIES`, чтобы `aws:SourceIp` и IP в аудите оставались верными.
