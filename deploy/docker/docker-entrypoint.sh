#!/bin/sh
set -e

DATA_DIR="${STORAGE_DATA_DIR:-/data}"
NONROOT_UID=65532
NONROOT_GID=65532

# Optional bind-mounted dev binary (Windows hosts cannot exec-mount over /storage-server directly).
SERVER_BIN="${DATASAFE_SERVER_BIN:-/storage-server}"
if [ -f /storage-server-bin ]; then
  cp /storage-server-bin /tmp/storage-server
  chmod 755 /tmp/storage-server
  SERVER_BIN=/tmp/storage-server
fi

# STORAGE_ERASURE_DATA_PATHS entries are nodeID:/path. Strip the node prefix
# so mkdir/chown operate on the filesystem path, not a literal "n1:/data/...".
erasure_fs_path() {
  spec=$(printf '%s' "$1" | tr -d ' ')
  case "$spec" in
    *:*)
      prefix=${spec%%:*}
      rest=${spec#*:}
      # Keep Windows drive letters (C:\data or C:/data) intact.
      if [ "${#prefix}" -eq 1 ]; then
        printf '%s\n' "$spec"
      else
        printf '%s\n' "$rest"
      fi
      ;;
    *)
      printf '%s\n' "$spec"
      ;;
  esac
}

tls_readable_by_nonroot() {
  path=$1
  if command -v su-exec >/dev/null 2>&1; then
    su-exec "${NONROOT_UID}:${NONROOT_GID}" test -r "$path"
    return $?
  fi
  # Fallback when the helper is missing: owner or world-readable.
  owner=$(stat -c '%u' "$path" 2>/dev/null || stat -f '%u' "$path")
  mode=$(stat -c '%a' "$path" 2>/dev/null || stat -f '%OLp' "$path")
  [ "$owner" = "$NONROOT_UID" ] && return 0
  case "$mode" in
    *4|*5|*6|*7) return 0 ;;
  esac
  return 1
}

prepare_tls_path() {
  path=$1
  [ -n "$path" ] || return 0
  [ -e "$path" ] || return 0
  if tls_readable_by_nonroot "$path"; then
    return 0
  fi
  parent=$(dirname "$path")
  if [ -d "$parent" ]; then
    chown "${NONROOT_UID}:${NONROOT_GID}" "$parent" 2>/dev/null || true
  fi
  if chown "${NONROOT_UID}:${NONROOT_GID}" "$path" 2>/dev/null && tls_readable_by_nonroot "$path"; then
    return 0
  fi
  echo "datasafe: $path is not readable by UID ${NONROOT_UID}." >&2
  echo "datasafe: the container drops privileges to ${NONROOT_UID}:${NONROOT_GID} before starting storage-server." >&2
  echo "datasafe: chown ${NONROOT_UID}:${NONROOT_GID} $path and keep private keys at mode 0600." >&2
  echo "datasafe: if the TLS mount is read-only, recreate it owned by UID ${NONROOT_UID}." >&2
  exit 1
}

if [ "$(id -u)" = "0" ]; then
  if [ "${STORAGE_READ_ONLY:-false}" != "true" ]; then
    mkdir -p "$DATA_DIR/objects/buckets"
    chown -R "${NONROOT_UID}:${NONROOT_GID}" "$DATA_DIR"
  fi
  # Erasure shard volumes are separate mounts; ensure nonroot can write shards.
  if [ "${STORAGE_OBJECT_BACKEND:-fs}" = "erasure" ]; then
    if [ -n "${STORAGE_ERASURE_DATA_PATHS:-}" ]; then
      OLDIFS=$IFS
      IFS=,
      for shard_spec in $STORAGE_ERASURE_DATA_PATHS; do
        shard_path=$(erasure_fs_path "$shard_spec")
        if [ -n "$shard_path" ]; then
          mkdir -p "$shard_path"
          chown -R "${NONROOT_UID}:${NONROOT_GID}" "$shard_path"
        fi
      done
      IFS=$OLDIFS
    elif [ -d /shards ]; then
      chown -R "${NONROOT_UID}:${NONROOT_GID}" /shards
    fi
  fi
  prepare_tls_path "${STORAGE_TLS_KEY_FILE:-}"
  prepare_tls_path "${STORAGE_TLS_CERT_FILE:-}"
  prepare_tls_path "${STORAGE_TLS_CA_FILE:-}"
  prepare_tls_path "${STORAGE_TLS_CLIENT_CA_FILE:-}"
  exec su-exec "${NONROOT_UID}:${NONROOT_GID}" "$SERVER_BIN" "$@"
fi

exec "$SERVER_BIN" "$@"
