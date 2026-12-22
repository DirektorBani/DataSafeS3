#!/usr/bin/env bash
# Make the published baseline image available under the canonical GitVerse name
# that the gate, upgrade, and list-buckets scripts expect.
#
# Canonical registry: gitverse.ru/direktorbani/datasafe-storage-server
# Tags older than the GitVerse cutover (v1.5.0 among them) still exist only on
# the historical GHCR copy. Pull GitVerse first; if that tag is absent, pull
# GHCR and retag locally. Nothing is pushed.
set -euo pipefail

TAG="${1:-v1.5.0}"
CANON="gitverse.ru/direktorbani/datasafe-storage-server:${TAG}"
LEGACY="ghcr.io/direktorbani/datasafe-storage-server:${TAG}"

if docker image inspect "$CANON" >/dev/null 2>&1; then
  echo "baseline already present: $CANON"
  exit 0
fi

if docker pull "$CANON"; then
  echo "pulled canonical baseline $CANON"
  exit 0
fi

echo "canonical baseline $CANON is unavailable; pulling historical $LEGACY"
docker pull "$LEGACY"
docker tag "$LEGACY" "$CANON"
docker image inspect "$CANON" >/dev/null
echo "retagged $LEGACY as $CANON"
