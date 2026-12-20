# GOST-TLS proxy profile

English operator guide: [docs/operations-guide/en/gost-tls.md](../../docs/operations-guide/en/gost-tls.md).
Russian: [docs/operations-guide/ru/gost-tls.md](../../docs/operations-guide/ru/gost-tls.md).

This directory holds reverse-proxy templates. `storage-server` native TLS uses Go `crypto/tls` (RSA/ECDSA). GOST cipher suites are terminated by nginx or stunnel built with CryptoPro, Lissi, or an OpenSSL GOST engine that the operator installs.

The default `nginx:1.27-alpine` image in the Compose overlay does **not** include GOST suites. Replace `DATASAFE_GOST_NGINX_IMAGE` with a GOST-capable build before expecting those ciphers to negotiate.
