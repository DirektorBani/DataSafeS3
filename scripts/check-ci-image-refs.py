#!/usr/bin/env python3
"""Fail when GitHub CI pulls or tags DataSafe images under a non-canonical registry.

Helm, Compose, installers, and the gate/upgrade scripts use
gitverse.ru/direktorbani/datasafe-storage-server. The GitHub mirror workflow
must load that same local name. Historical GHCR copies are allowed only inside
scripts/ci/pull-baseline-image.sh, which retags them to the canonical name.
"""

from __future__ import annotations

import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
CI = ROOT / ".github/workflows/ci.yml"
PULL = ROOT / "scripts/ci/pull-baseline-image.sh"
HELM = ROOT / "scripts/helm-kind-smoke.sh"
CANON = "gitverse.ru/direktorbani/datasafe-storage-server"


def fail(msg: str) -> None:
    print(f"ci image refs: {msg}", file=sys.stderr)
    sys.exit(1)


def main() -> None:
    ci = CI.read_text(encoding="utf-8")
    pull = PULL.read_text(encoding="utf-8")
    helm = HELM.read_text(encoding="utf-8")
    errors: list[str] = []

    if "ghcr.io/direktorbani/" in ci:
        errors.append(".github/workflows/ci.yml still names ghcr.io/direktorbani images")
    if "docker login ghcr.io" in ci:
        errors.append(".github/workflows/ci.yml still logs in to ghcr.io")
    if ci.count("bash scripts/ci/pull-baseline-image.sh v1.5.0") < 3:
        errors.append("ci.yml must pull the v1.5.0 baseline through scripts/ci/pull-baseline-image.sh in single-node-gate, list-buckets-clients, and upgrade-16")
    if f'docker tag datasafe-storage-server:ci "{CANON}:${{tag}}"' not in ci:
        errors.append("helm-smoke must tag the CI image as the canonical GitVerse repository")
    if f'docker tag datasafe-storage-server:gate "{CANON}:${{tag}}"' not in ci:
        errors.append("single-node-gate installer step must tag the gate image as the canonical GitVerse repository")

    if CANON not in pull:
        errors.append("pull-baseline-image.sh must use the canonical GitVerse repository")
    if "ghcr.io/direktorbani/datasafe-storage-server" not in pull:
        errors.append("pull-baseline-image.sh must keep the historical GHCR fallback for pre-GitVerse tags")
    if "docker tag" not in pull:
        errors.append("pull-baseline-image.sh must retag a GHCR fallback to the canonical name")

    if f'IMAGE="{CANON}:${{TAG}}"' not in helm:
        errors.append("helm-kind-smoke.sh must inspect the canonical GitVerse image name")

    for script in (
        ROOT / "scripts/single-node-gate.sh",
        ROOT / "scripts/list-buckets-clients.sh",
        ROOT / "scripts/ci/upgrade-15-to-16.sh",
        ROOT / "scripts/ci/rolling-upgrade.sh",
    ):
        text = script.read_text(encoding="utf-8")
        if f"{CANON}:v1.5.0" not in text:
            errors.append(f"{script.relative_to(ROOT)} must default to {CANON}:v1.5.0")

    if errors:
        for err in errors:
            print(f"ci image refs: {err}", file=sys.stderr)
        sys.exit(1)
    print("ci image refs use gitverse.ru/direktorbani and retag any historical GHCR baseline")


if __name__ == "__main__":
    main()
