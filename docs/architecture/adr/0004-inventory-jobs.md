# ADR 0004: Inventory jobs

**Status:** Accepted  
**Date:** 2026-07-10 (updated 2026-12-20)  
**Related:** A4 · Governance Evidence Pack v1.4 · Feature 6 AI & Data-Lake Pack

## Context

Operators need capacity / listing exports for compliance and planning without full MSP billing. Analytics tools also expect AWS-style scheduled inventory in CSV or Parquet.

## Decision

`internal/inventory.InventoryJob` + Admin API jobs writing CSV or Parquet (download and optional dest-bucket). Works on **Bolt and Postgres**. In-process job registry (not durable across restart). Cap 100 000 objects/job.

S3 Bucket Inventory Configuration APIs store Daily/Weekly jobs on the bucket. A leader-side scheduler writes `manifest.json`, `manifest.checksum`, and CSV or Apache Parquet to the destination bucket.

## Runtime

Package `internal/inventory` + `internal/api/inventory_handlers.go` + `internal/api/inventory_scheduler.go` + `internal/api/s3/inventory.go`. Compatibility notes: `docs/compatibility-datalake.md`.
