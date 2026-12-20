# ADR 0004: задания inventory

**Статус:** принято  
**Дата:** 2026-07-10 (обновлено 2026-12-20)  
**Связано:** A4 · Governance Evidence Pack v1.4 · Feature 6 AI & Data-Lake Pack

## Контекст

Операторам нужны выгрузки ёмкости и списков объектов для контроля и планирования. Аналитическим системам нужны плановые отчёты inventory в CSV или Parquet.

## Решение

`internal/inventory.InventoryJob` и Admin API пишут CSV или Parquet (скачивание и необязательный бакет назначения). Работает на **Bolt и Postgres**. Реестр заданий в процессе (не переживает перезапуск). Не больше 100 000 объектов на задание.

API конфигурации S3 Bucket Inventory хранит задания Daily/Weekly на бакете. Планировщик на лидере пишет `manifest.json`, `manifest.checksum` и CSV или Apache Parquet в бакет назначения.

## Реализация

Пакет `internal/inventory`, `internal/api/inventory_handlers.go`, `internal/api/inventory_scheduler.go`, `internal/api/s3/inventory.go`. Совместимость: `docs/ru/compatibility-datalake.md`.
