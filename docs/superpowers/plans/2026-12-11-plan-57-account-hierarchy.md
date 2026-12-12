# Plan 57 — Account hierarchy implementation plan

Design: [2026-12-11-plan-57-account-hierarchy-design.md](../specs/2026-12-11-plan-57-account-hierarchy-design.md).

- [x] **Task 1 — Observation.** Read the public Account object reference and the status code list; write the compatibility record and register sources `h1`–`h3`.
- [x] **Task 2 — Shared hierarchy check.** `internal/records/hierarchy.go` with `before`, `restored` and `placementValid`; `campaign.go` and `undelete_invariants.go` use it. Check: `TestCampaignHierarchy`, `TestCampaignAncestorLocksFollowRecountOrder`.
- [x] **Task 3 — Field and migration.** `ParentId` after `OwnerId` in `internal/metadata/seed.go`; `0024_account_hierarchy.sql` registered in `migrate.go`. Check: `go test ./internal/migration ./internal/metadata`.
- [x] **Task 4 — Account hook.** `account_hierarchy.go`; the Account hook gains `Before`; undelete uses `accountTree.restored`. Check: `TestAccountHierarchyRules`, `TestAccountHierarchyDeleteAndUndelete`.
- [x] **Task 5 — Layout.** `internal/layout/body.go`: `ParentId` in Account Information, a Child Accounts related list. Check: `go test ./internal/layout`.
- [x] **Task 6 — Queries and load.** `TestAccountHierarchyQueries`, `TestAccountHierarchyLoads`.
- [x] **Task 7 — Acceptance (CI only).** Step `accounts/jsforce-hierarchy` in `compat/clients/node/src/candidate-account-hierarchy.ts`, listed in `candidate-acceptance-oauth-steps.ts` and the contract test.
- [x] **Task 8 — Records.** Plan 45 gap G45-18 closed, paths README, roadmap record, OpenSpec tasks.

The migration takes its final number when the branch merges (CONTRIBUTING.md,
"Migration numbers").
