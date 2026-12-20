# Production Compose

По-русски: [docs/ru/deploy-production.md](../../../docs/ru/deploy-production.md).



One storage container, Bolt metadata, a Caddy edge, and a named volume. `STORAGE_DEV` is `false` in the compose file. Caddy does not forward `/metrics`. The S3 port is bound to `127.0.0.1` only.

```bash
cp deploy/compose/production/.env.example deploy/compose/production/.env
# edit the secrets
docker compose --env-file deploy/compose/production/.env \
  -f deploy/compose/production/docker-compose.yml up -d
```

Open `http://127.0.0.1:8080`, change the admin password, and finish setup. S3 is `http://127.0.0.1:9000` on the host.

TLS: place `fullchain.pem` and `privkey.pem` in `deploy/compose/production/certs` and add `--profile tls`. Native TLS on `storage-server` is documented in [docs/operations-guide/en/tls.md](../../../docs/operations-guide/en/tls.md). GOST cipher suites use [deploy/gost-tls](../../gost-tls/README.md).

Virtual-hosted S3: set `STORAGE_S3_DOMAIN` (for example `s3.example.com`), publish wildcard DNS `*.s3.example.com`, and use a certificate that covers the wildcard. Caddy forwards the original `Host` header. See [docs/compatibility-datalake.md](../../../docs/compatibility-datalake.md).

Default images are `gitverse.ru/direktorbani/datasafe-storage-server:v1.7.0` and `gitverse.ru/direktorbani/datasafe-console:v1.7.0` (GitVerse registry, public). To use a mirror or a locally built image, set `DATASAFE_SERVER_IMAGE` and `DATASAFE_CONSOLE_IMAGE` in `.env`.

Backups and the rest of the go-live list: [docs/production-checklist.md](../../../docs/production-checklist.md).
