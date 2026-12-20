English | **[Русский](../ru/tls.md)**

# Native TLS and mTLS

Production default: terminate TLS. `storage-server` can do that itself, or you can keep a reverse proxy (Caddy, Ingress, nginx) in front. HTTP on a private network stays supported.

Native TLS uses Go `crypto/tls`: TLS 1.2 and 1.3, ECDHE AES-GCM and ChaCha20-Poly1305. GOST cipher suites are a separate proxy profile; see [gost-tls.md](gost-tls.md).

Source: [https://gitverse.ru/DirektorBani/DataSafeS3](https://gitverse.ru/DirektorBani/DataSafeS3)

## Modes

| Mode | How certificates appear | Reload |
|------|-------------------------|--------|
| `pem` | `STORAGE_TLS_CERT_FILE` and `STORAGE_TLS_KEY_FILE` | File change or `SIGHUP`, listener stays up |
| `internal-ca` | Reuses `internal/cluster/pki` (same CA directory as trusted clusters) | Re-issue before expiry, then hot-reload |
| `self-signed` | Process writes a self-signed leaf into `STORAGE_TLS_CERT_DIR` | Same as internal-ca |
| `acme` | Let's Encrypt, or `STORAGE_TLS_ACME_DIRECTORY_URL` for step-ca / Vault PKI | autocert cache |

TLS turns on when `STORAGE_TLS_ENABLED=true`, when cert and key files are set, or when `STORAGE_TLS_MODE` is set. Leave all of those empty to keep HTTP for a proxy.

## Quick start

```bash
storage-cli tls init --mode internal-ca --hosts s3.example.com,127.0.0.1 \
  --out-dir /var/lib/datasafes3/tls --ca-dir /var/lib/datasafes3/cluster-certs \
  --env-file /etc/datasafes3/datasafes3.env
# then restart, or send SIGHUP to the storage-server process
curl --cacert /var/lib/datasafes3/cluster-certs/ca.pem https://s3.example.com:9000/healthz
```

`storage-cli tls init --mode pem --cert fullchain.pem --key privkey.pem --hosts s3.example.com` checks the pair, key permissions (`0600`), validity dates, and SANs, then prints a verification checklist.

The official container starts as root and then drops to UID `65532`. Private keys stay `0600`, so they must be owned by `65532:65532`. `storage-cli tls init --owner 65532:65532` writes that ownership. If the files are already on a writable mount, `docker-entrypoint.sh` repairs ownership before `su-exec`. A read-only mount that UID `65532` cannot read fails with an explicit error.

## Environment

| Variable | Default | Meaning |
|----------|---------|---------|
| `STORAGE_TLS_ENABLED` | false | Force TLS on |
| `STORAGE_TLS_MODE` | inferred | `pem`, `internal-ca`, `self-signed`, `acme` |
| `STORAGE_TLS_CERT_FILE` / `STORAGE_TLS_KEY_FILE` | | PEM leaf (or full chain) and key |
| `STORAGE_TLS_CERT_DIR` | `$STORAGE_DATA_DIR/tls` | Issued certs for internal-ca / self-signed |
| `STORAGE_TLS_HOSTS` | localhost | DNS names and IPs for issued certs |
| `STORAGE_TLS_MIN_VERSION` | `1.2` | `1.2` or `1.3` |
| `STORAGE_TLS_CLIENT_AUTH` | `none` | `request`, `require`, `verify-if-given`, `require-and-verify` |
| `STORAGE_TLS_CLIENT_CA_FILE` | | PEM pool for client certs. Internal-ca can use the cluster CA |
| `STORAGE_TLS_INTERNAL_CA_DIR` | cluster cert dir | PKI directory |
| `STORAGE_TLS_ACME_EMAIL` | | ACME account contact |
| `STORAGE_TLS_ACME_DOMAINS` | | Comma-separated hostnames |
| `STORAGE_TLS_ACME_DIRECTORY_URL` | Let's Encrypt | Custom ACME directory |
| `STORAGE_TLS_ACME_CACHE_DIR` | `$STORAGE_TLS_CERT_DIR/acme` | Account and cert cache |
| `STORAGE_TLS_ACME_HTTP_ADDR` | `:80` | HTTP-01 listener. Set `off` to use TLS-ALPN-01 only |
| `STORAGE_CONSOLE_ADDR` | empty | Optional second listener for console/admin |
| `STORAGE_CONSOLE_DIR` | empty | Static console files for that listener |
| `STORAGE_CONSOLE_TLS` | same as API TLS | Terminate TLS on the console listener |

## Hot reload

Replacing the PEM files, or sending `SIGHUP`, loads the new certificate for new handshakes. The TCP listener is not closed. A bad file is logged and the previous certificate stays in use.

Send `SIGHUP` to the process to reload (`kill -HUP <pid>`). Replacing the PEM files is enough when the file watcher is running.

## mTLS

Set `STORAGE_TLS_CLIENT_AUTH=require-and-verify` and a client CA. The verified client certificate Common Name and SAN values are stored on the request, written to request logs, and recorded on audit rows (`client_cert_cn`, `client_cert_san`).

## Console and admin

The S3 API and the admin API share `STORAGE_ADDR`. Set `STORAGE_CONSOLE_ADDR=:8080` to open a second listener. With `STORAGE_CONSOLE_DIR` pointing at a console `dist` directory, that listener serves the SPA and proxies `/api` and `/healthz`. TLS on that listener follows `STORAGE_CONSOLE_TLS`.

Caddy and Ingress remain valid. Bind the API to localhost when the proxy is the public TLS endpoint.

## ACME

HTTP-01 needs port 80 reachable at the ACME names. TLS-ALPN-01 runs on the TLS listener (`acme-tls/1`). For an internal CA, set `STORAGE_TLS_ACME_DIRECTORY_URL` to that CA's ACME directory.

## Console status

Administrators see TLS mode, version, mTLS, expiry, and hot-reload on **Settings → Security posture**. The same object is `tls` in `GET /api/v1/settings/security-status`.

## Reverse proxy

If a proxy already terminates TLS, leave native TLS off and set `STORAGE_TRUSTED_PROXIES` to the proxy addresses so `aws:SourceIp` and audit IPs stay correct.
