# Plan 81 — Collaborative forecasting: implementation plan

> **For agentic workers:** implement task by task; steps use checkbox (`- [ ]`) syntax for tracking. Each task ends in one signed-off commit.

**Goal:** Forecast items exist as Salesforce's `ForecastingItem`: opportunity revenue per user, month and forecast category, rolled up the role hierarchy, with quotas and manager adjustments, visible to the right users and always up to date.

**Architecture:** Three tables in `sc_setup` (forecast types, quotas, adjustments) and two views (periods, forecast items) in migration `0047_forecasting.sql`, seeded by `internal/metadata/seed_forecast.go`. The item view sums opportunities through Plan 34's role closure and applies adjustments; the access predicate in `internal/soql` picks each reader's rows. `internal/records/setup_write_forecast.go` holds the write rules. `internal/load` maps the forecast type and loads quotas and adjustments. The app gets a Forecasts page.

**Tech Stack:** Go, PostgreSQL 17, Vue 3 + TypeScript. No new dependency.

**Spec:** [design](../specs/2026-12-20-plan-81-forecasting-design.md) ·
**Record:** [docs/compat/plan-81-forecasting.md](../../compat/plan-81-forecasting.md) (D81-01…10, G81-01…15) ·
**Brief:** [plan-81-forecasting.md](../../paths/plan-81-forecasting.md) ·
**Issue:** [#143](https://github.com/occupysaas/salescompel/issues/143) · **Builds on:** Plans 34 and 38.

## Task 1: Sources, design and the record

- [x] Read the public object reference (S1–S5). No org with the feature was available.
- [x] Write the design and the record, with the brief's two decisions answered.

## Task 2: Objects and the calculation

- [x] Migration `0047_forecasting.sql`: three tables, the `periods` and `forecasting_items` views, catalog rows and the forecast type for existing tenants.
- [x] `internal/metadata/seed_forecast.go`; key prefixes; the forecast type of a new tenant.
- [x] Test the view's arithmetic in SQL: `TestForecastingItemsView`.

## Task 3: Who reads and who writes

- [x] Read limits in `internal/soql/sharing.go` (D81-07) and object access in `internal/policy`.
- [x] Write rules in `internal/records/setup_write_forecast.go` (D81-08).
- [x] Tests: `TestForecastItemsAndAdjustments`, `TestForecastQuotasAndPeriods`, the access matrix.

## Task 4: Dry run and load

- [x] `object-calculated`; the forecast type by name, `forecast-type-unmapped`, source IDs kept.
- [x] Tests: `TestForecastDataClassified`, `TestLoadForecasts`.

## Task 5: App

- [x] The Forecasts page, its navigation entry and messages in five catalogs.
- [x] `web/test/forecasts.test.ts`.

## Task 6: Docs, checks and review

- [x] `docs/compatibility.md`, the migration docs, `docs/paths/README.md`, the OpenSpec change.
- [x] `go vet`, `gofmt`, the touched packages' tests, the CI core test list, the web tests and build, the file-size, migration and DCO checks, the offline lab check; an independent review of the diff.
