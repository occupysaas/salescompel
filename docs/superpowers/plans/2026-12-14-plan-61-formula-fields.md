# Plan 61 — Formula fields calculated: plan

Design: [2026-12-14-plan-61-formula-fields-design.md](../specs/2026-12-14-plan-61-formula-fields-design.md).
Record: [docs/compat/plan-61-formula-fields.md](../../compat/plan-61-formula-fields.md).

| # | Task | Files | Check |
|---|---|---|---|
| 1 | Observation from public documentation; record | `docs/compat/plan-61-formula-fields.md` | reviewed |
| 2 | Catalog: formula spec on a field, the load hook, computed columns | `internal/metadata/formula_fields.go`, `model.go`, `catalog.go` | `go test ./internal/metadata` |
| 3 | Engine: definitions, which formulas are calculated, inlining a field's own formula, references | `internal/formula/fields.go`, `fields_refs.go`, `bind.go`, `eval.go` | `go test ./internal/formula` |
| 4 | SOQL source with calculated columns | `internal/soql/source_formula.go`, `source_views.go`, `compile.go`, `bind.go` | platform read tests |
| 5 | Deploy check and ordering, retrieve, destructive delete, delete guard | `internal/metadeploy/formula_fields.go`, `fields.go`, `destructive.go`, `internal/validation/delete_guard.go` | `go test ./internal/metadeploy` |
| 6 | Dry run and fixtures | `internal/dryrun`, `compat/fixtures/plan-44/formula*` | `go test ./internal/dryrun`, platform dry-run tests |
| 7 | Setup endpoints and OpenAPI contract | `internal/platform/http_formula_fields.go`, `api/candidate-openapi.yaml` | platform tests, Node contract test |
| 8 | Setup page and translations | `web/src/setup/`, `locales/messages/` | `npm test`, `vue-tsc`, `vite build` |
| 9 | Acceptance step | `compat/clients/node/src/candidate-formula-fields.ts` | CI |
| 10 | Records, paths README, final review | `docs/` | file size, DCO |
