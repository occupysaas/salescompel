# Plan 77 — Duplicate and matching rules: plan

Design: [2026-12-19-plan-77-duplicate-rules-design.md](../specs/2026-12-19-plan-77-duplicate-rules-design.md).
Record: [docs/compat/plan-77-duplicate-rules.md](../../compat/plan-77-duplicate-rules.md).

| # | Task | Files | Check |
|---|---|---|---|
| 1 | Observation from public documentation; record | `docs/compat/plan-77-duplicate-rules.md` | reviewed |
| 2 | Matching methods and their comparisons | `internal/duplicates/algorithms.go`, `normalize.go`, `names.go`, `methods.go` | `go test ./internal/duplicates` |
| 3 | Rule model, filter logic, XML, standard rules, loader | `internal/duplicates/rules.go`, `logic.go`, `standard.go`, `load.go` | `go test ./internal/duplicates` |
| 4 | The check and its candidate query; the save stage | `internal/duplicates/check.go`, `candidates.go`, `internal/records/duplicate_rules.go`, `pipeline.go` | platform tests |
| 5 | Error member and request header on every REST route | `internal/contract/error.go`, `internal/platform/http.go`, `collections.go`, `composite_tree.go` | platform tests |
| 6 | Deploy checks, list, describe, retrieve | `internal/metadeploy/duplicate_rules.go`, `list.go`, `generate.go`, `describe.go`, `manifest.go`, `retrieve.go` | `go test ./internal/metadeploy` |
| 7 | Dry run and fixtures | `internal/dryrun`, `compat/fixtures/plan-44/duplicate-rule*`, `docs/migration/dry-run-codes.md` | `go test ./internal/dryrun` |
| 8 | OpenAPI contract | `api/candidate-openapi.yaml` | Node contract test, platform traffic test |
| 9 | App dialog and translations | `web/src/api.ts`, `web/src/records/`, `locales/messages/` | `npm test`, `vue-tsc`, `vite build` |
| 10 | Acceptance step | `compat/clients/node/src/candidate-duplicate-rules.ts` | CI |
| 11 | Records, paths README, final review | `docs/` | file size, DCO |
