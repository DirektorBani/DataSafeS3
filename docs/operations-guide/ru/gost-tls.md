**[English](../en/gost-tls.md)** | Русский

# Профиль прокси GOST-TLS

Встроенный TLS `storage-server` — это Go `crypto/tls` с сертификатами RSA или ECDSA. Наборы GOST (RFC 9189, `GOST2012-GOST8912-GOST8912`, Кузнечик, Магма) он **не** реализует.

Чтобы клиент видел GOST TLS, поставьте обратный прокси. Шаблоны лежат в `deploy/gost-tls/`:

- `nginx/nginx-gost.conf` — nginx со списком GOST и комментариями engine
- `stunnel/stunnel-gost.conf` — вариант для stunnel
- `openssl-gost.cnf.example` — фрагмент OpenSSL engine
- `docker-compose.gost-tls.yml` — оверлей Compose
- `helm/values-gost-tls.yaml` — заметки для Helm

Прокси должен быть собран с библиотекой GOST, которую ставите **вы**: CryptoPro CSP, Lissi CSP или OpenSSL GOST engine. DataSafeS3 эти библиотеки не поставляет и не заявляет сертификат соответствия для GOST TLS. Образ Compose по умолчанию `nginx:1.27-alpine` наборы GOST не содержит; задайте `DATASAFE_GOST_NGINX_IMAGE` на сборку с GOST.

Во внутренней сети прокси ходит к `storage-server:9000` по HTTP. Укажите адреса прокси в `STORAGE_TRUSTED_PROXIES`.

CI проверяет, что шаблоны называют наборы GOST и точки подключения CryptoPro / Lissi / OpenSSL (`go test ./internal/tlsconfig -run TestGOSTProfileConfigs`).

Репозиторий: [https://gitverse.ru/DirektorBani/DataSafeS3](https://gitverse.ru/DirektorBani/DataSafeS3)

## Шаги

1. Установите GOST CSP или OpenSSL engine от поставщика.
2. Выпустите серверный сертификат GOST этим CSP.
3. Укажите сертификат и ключ в шаблоне nginx или stunnel.
4. Раскомментируйте строку `ssl_engine` / `engine` (`cryptopro`, `lissi` или `gost`).
5. Оставьте `storage-server` на HTTP во внутренней сети, встроенный TLS выключен.
6. Проверьте, что клиент согласовал набор GOST. `/metrics` на публичный прокси не выносите.
