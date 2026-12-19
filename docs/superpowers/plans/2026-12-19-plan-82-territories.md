# Plan 82 — Enterprise Territory Management: implementation plan

> **For agentic workers:** implement task by task; steps use checkbox (`- [ ]`) syntax for tracking. Each task ends in one signed-off commit.

**Goal:** Territory models, types, territories, user and account assignments and account assignment rules exist as Salesforce's `Territory2…` objects, and the territories of the active model give their users access to accounts, opportunities and contacts on every path.

**Architecture:** Eight setup objects in `sc_setup` (migration `0037_territories.sql`, seeded by `internal/metadata`). `internal/records` writes them and rebuilds the sharing closure, which now holds each user's territories; `internal/soql`'s access predicate reads account assignments against it. Assignment rules are rendered by the roll-up filter builder and run on account saves and on demand. `internal/metadeploy` deploys the four territory metadata types into the tables; `internal/load` maps models, types and territories by name. The app gets Setup → Territories.

**Tech Stack:** Go, PostgreSQL 17, Vue 3 + TypeScript. No new dependency.

**Spec:** [design](../specs/2026-12-19-plan-82-territories-design.md) ·
**Record:** [docs/compat/plan-82-territories.md](../../compat/plan-82-territories.md) (D82-01…15, G82-01…18) ·
**Brief:** [plan-82-territories.md](../../paths/plan-82-territories.md) ·
**Issue:** [#144](https://github.com/occupysaas/salescompel/issues/144) · **Builds on:** Plan 34.

## Task 1: Sources, design and the record

- [x] Read the public object and metadata references (S1–S7). No org with the feature was available.
- [x] Write the design and the record, with the brief's two open decisions answered.

## Task 2: Objects and storage

- [x] Migration `0037_territories.sql`: the eight tables, group columns, the `AccountShare` view, catalog rows for existing tenants.
- [x] `internal/metadata/seed_territory.go`; group types and row causes; key prefixes.
- [x] `internal/records/setup_write_territory.go`: the writes and their refusals (D82-02, D82-03, D82-05, D82-06).

## Task 3: Access

- [x] Closure: territory groups and the territories a user reaches (`sharing_closure.go`).
- [x] Predicate terms for Account, Opportunity and Contact, and what non-admins read of the territory objects (`internal/soql/sharing.go`).
- [x] Tests: `TestTerritoryAccess`, `TestTerritoryObjectRules`.

## Task 4: Assignment rules

- [x] `internal/records/territory_rules.go`: plan, placements, reconcile; on save and on demand.
- [x] `POST candidate/territories/runRules`, its OpenAPI entry and inventory.
- [x] Test: `TestTerritoryAssignmentRules`.

## Task 5: Metadata API, dry run and load

- [x] Component names in `internal/mdapi`; the four appliers, the end-of-deploy write and destructive changes in `internal/metadeploy/territories.go`.
- [x] Dry run code `territory-rule-inactive`; load natural keys and `territory-unmapped`.
- [x] Tests: `TestDeployTerritories`, `TestTerritoryMetadataClassified`, `TestLoadTerritories`.

## Task 6: App

- [x] Setup → Territories and the territory page; messages in five catalogs.
- [x] `web/test/territories.test.ts`.

## Task 7: Docs, checks and review

- [x] `docs/compatibility.md`, the migration docs, `docs/paths/README.md`, the OpenSpec change.
- [x] `go vet`, `gofmt`, the touched packages' tests, the web tests and build, the file-size, migration and DCO checks, the offline lab check; an independent review of the diff.
