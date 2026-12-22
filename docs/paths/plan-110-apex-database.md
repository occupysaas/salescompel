# Plan 110 — SOQL, SOSL and DML in Apex

Issue: [#206](https://github.com/occupysaas/salescompel/issues/206)

## Track and dependencies

- **Track:** X — Apex
- **Size:** Full (needs its own design first)
- **Needs:** [Plan 109](plan-109-apex-interpreter.md) ([#205](https://github.com/occupysaas/salescompel/issues/205))
- **Roadmap:** §5 item 6 ([#90](https://github.com/occupysaas/salescompel/issues/90)). Scheduled on 2026-12-21 by maintainer decision ([design](../superpowers/specs/2026-12-21-apex-paths-design.md)). It merges whenever it is ready and never holds up the first release.

## Why

Nearly every Apex class queries and writes records. This connects the runtime to the SOQL engine and the one record service.

## Scope

If anything here seems to need more, raise it under "Decisions needed" rather than widening the plan.

- Inline SOQL and SOSL with bind variables, relationship results, aggregate results and `for` loops over queries.
- DML statements and `Database` methods (`insert`, `update`, `upsert`, `delete`, `undelete`, `merge`) with partial success and `Database.SaveResult`.
- Savepoints and rollback, and one database transaction per Apex transaction.
- Governor limits: queries, rows, DML statements and DML rows, with their limit exceptions.
- `with sharing`, `without sharing`, `inherited sharing`, and `WITH USER_MODE` / `AccessLevel` for CRUD and field-level security.

## Out of scope

- Triggers (Plan 111).
- Dynamic SOQL (Plan 113).

## Code areas

Likely to touch:

- `internal/apex`, `internal/soql`, `internal/records`, `internal/policy`
- `docs/compat/plan-110-apex-database.md`

## Risks

- Sharing mode defaults differ by entry point; get each from the reference org.

## Decisions needed

- How an Apex transaction maps to `records.Tx` and the save pipeline's automation.

## Keeping tests fast

See [AGENTS.md](../../AGENTS.md#keeping-tests-fast). For this plan:

- Define the database access as an interface. Bind variables, `for` loops, result types and limit counting run against a fake, in parallel.
- Database tests cover the real boundary: savepoints, sharing modes and partial success, on one tenant with lowered governor limits.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Follow the roadmap's plan shape (§1, "Every plan keeps the same shape"), starting with Task 1: observation.
3. Spec: `docs/superpowers/specs/YYYY-MM-DD-plan-110-apex-database-design.md`
4. Plan: `docs/superpowers/plans/YYYY-MM-DD-plan-110-apex-database.md`
5. OpenSpec change: `openspec/changes/plan-110-apex-database/`
6. Branch on your fork: `plan-110-apex-database`. The pull request says `Closes #<issue>`.
