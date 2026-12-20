English | **[Русский](../ru/gost-tls.md)**

# GOST-TLS proxy profile

Native `storage-server` TLS is Go `crypto/tls` with RSA or ECDSA certificates. It does **not** implement GOST cipher suites (RFC 9189, `GOST2012-GOST8912-GOST8912`, Kuznyechik, Magma).

To present GOST TLS to clients, put a reverse proxy in front. The templates live in `deploy/gost-tls/`:

- `nginx/nginx-gost.conf` — nginx with GOST cipher list and engine plug-in comments
- `stunnel/stunnel-gost.conf` — stunnel equivalent
- `openssl-gost.cnf.example` — OpenSSL engine fragment
- `docker-compose.gost-tls.yml` — Compose overlay
- `helm/values-gost-tls.yaml` — Helm overlay notes

The proxy must be built against a GOST library that **you** install: CryptoPro CSP, Lissi CSP, or an OpenSSL GOST engine. DataSafeS3 does not ship those libraries and does not claim a certificate of conformity for GOST TLS. The default Compose image `nginx:1.27-alpine` does not include GOST suites; set `DATASAFE_GOST_NGINX_IMAGE` to a GOST-capable build.

Inside the private network the proxy speaks HTTP to `storage-server:9000`. Set `STORAGE_TRUSTED_PROXIES` to the proxy addresses.

CI validates that the templates name the GOST cipher suites and the CryptoPro / Lissi / OpenSSL engine plug-in points (`go test ./internal/tlsconfig -run TestGOSTProfileConfigs`).

Repository: [https://gitverse.ru/DirektorBani/DataSafeS3](https://gitverse.ru/DirektorBani/DataSafeS3)

## Steps

1. Install a GOST CSP or OpenSSL engine from the vendor.
2. Issue a GOST server certificate with that CSP.
3. Point the nginx or stunnel template at the certificate and key.
4. Uncomment the matching `ssl_engine` / `engine` line (`cryptopro`, `lissi`, or `gost`).
5. Keep `storage-server` on HTTP on the compose or cluster network, native TLS off.
6. Confirm the client negotiates a GOST suite. `/metrics` stays off the public proxy.
