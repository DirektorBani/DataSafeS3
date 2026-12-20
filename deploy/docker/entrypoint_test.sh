#!/bin/sh
# Verify docker-entrypoint path stripping and TLS permission repair.
set -eu
ROOT="$(CDPATH= cd -- "$(dirname "$0")/../.." && pwd)"
ENTRY="$ROOT/deploy/docker/docker-entrypoint.sh"
TMP="$(mktemp -d)"
chmod 755 "$TMP"
trap 'rm -rf "$TMP"' EXIT

fail() { echo "entrypoint_test: $*" >&2; exit 1; }

# Extract helpers by running a dry stub server.
STUB="$TMP/stub"
cat > "$STUB" <<'EOF'
#!/bin/sh
exit 0
EOF
chmod 755 "$STUB"
chmod 755 "$TMP"

if ! command -v su-exec >/dev/null 2>&1; then
  if [ -x "$ROOT/cmd/su-exec/su-exec" ]; then
    PATH="$ROOT/cmd/su-exec:$PATH"
  else
    (cd "$ROOT" && go build -o "$TMP/su-exec" ./cmd/su-exec)
    PATH="$TMP:$PATH"
  fi
  export PATH
fi

DATA="$TMP/data"
SHARD="$TMP/erasure"
mkdir -p "$DATA"

STORAGE_DATA_DIR="$DATA" \
STORAGE_OBJECT_BACKEND=erasure \
STORAGE_ERASURE_DATA_PATHS="n1:$SHARD,n2:$TMP/other" \
DATASAFE_SERVER_BIN="$STUB" \
  sh "$ENTRY" >/dev/null

[ -d "$SHARD" ] || fail "expected shard dir $SHARD"
[ ! -e "$TMP/n1:$SHARD" ] || fail "created literal nodeID:path directory"
[ -d "$TMP/other" ] || fail "expected second shard dir"

if [ "$(id -u)" = "0" ]; then
  TLS="$TMP/tls"
  mkdir -p "$TLS"
  echo key > "$TLS/server-key.pem"
  echo cert > "$TLS/server.pem"
  chmod 600 "$TLS/server-key.pem"
  chmod 644 "$TLS/server.pem"
  chown 0:0 "$TLS/server-key.pem" "$TLS/server.pem" "$TLS"

  STORAGE_DATA_DIR="$DATA" \
  STORAGE_TLS_KEY_FILE="$TLS/server-key.pem" \
  STORAGE_TLS_CERT_FILE="$TLS/server.pem" \
  DATASAFE_SERVER_BIN="$STUB" \
    sh "$ENTRY" >/dev/null

  owner=$(stat -c '%u' "$TLS/server-key.pem")
  [ "$owner" = "65532" ] || fail "TLS key owner $owner, want 65532"
  mode=$(stat -c '%a' "$TLS/server-key.pem")
  [ "$mode" = "600" ] || fail "TLS key mode $mode, want 600"
fi

echo "entrypoint_test ok"
