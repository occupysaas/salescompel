# Plan 58 — Recently viewed implementation plan

Design: [2026-12-11-plan-58-recently-viewed-design.md](../specs/2026-12-11-plan-58-recently-viewed-design.md).

- [x] **Task 1 — Observation.** Read the public System Fields, RecentlyViewed and Recent List Views pages; write the compatibility record and register sources `v1`–`v3`.
- [x] **Task 2 — Catalog.** `internal/metadata/view_dates.go`; `LoadSnapshot` calls `addRecentViews`; the two fields join `systemFields`; `Recyclable` excludes `RecentlyViewed`; `policy` lets API users read it.
- [x] **Task 3 — Sources.** `internal/soql/source_views.go`; the compiler's three source call sites use it. Check: `go test ./internal/soql`.
- [x] **Task 4 — Views on write.** `internal/records/touched.go`, called from `create` and `update`. Check: `TestCreateAndUpdateRecordViews`.
- [x] **Task 5 — Recent list views.** `0024_recently_viewed.sql`, `internal/listviews/recent.go`, the handler branch and the runtime privilege allowlist. Check: `TestRecentListViews`.
- [x] **Task 6 — API description.** `recentListViews` in `api/candidate-openapi.yaml` and the operation inventory.
- [x] **Task 7 — Tests.** `recently_viewed_test.go`; Plan 42 tests start from an empty list; the describe golden file gains the fields.
- [x] **Task 8 — Acceptance (CI only).** Checks added to the `search/*` steps in `candidate-search.ts`.
- [x] **Task 9 — Records.** Plan 42 gaps G42-24 to G42-27 closed, paths README, roadmap record, OpenSpec tasks.

The migration takes its final number when the branch merges (CONTRIBUTING.md,
"Migration numbers").
