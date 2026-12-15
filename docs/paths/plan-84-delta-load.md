# Plan 84 — Delta load

Issue: [#146](https://github.com/occupysaas/salescompel/issues/146)

## Track and dependencies

- **Track:** D — Data in and out
- **Size:** Full (needs its own design first)
- **Needs:** [Plan 83](plan-83-delta-extraction.md) ([#145](https://github.com/occupysaas/salescompel/issues/145))
- **Roadmap:** §5 item 5 ([#89](https://github.com/occupysaas/salescompel/issues/89)). Scheduled on 2026-12-15 by maintainer decision ([design](../superpowers/specs/2026-12-15-sales-cutover-paths-design.md)). It merges whenever it is ready and never holds up the first release.

## Why

Today a rerun of `salescompel import load` skips rows it already loaded and never updates them, so the only way to take in later changes is to start again in a new tenant. Cutover needs the final changes applied on top of the earlier load.

## Scope

If anything here seems to need more, raise it under "Decisions needed" rather than widening the plan.

- `salescompel import load` of a delta bundle into the tenant that holds its base: changed records updated, new ones inserted, deletions applied (to the recycle bin), files and links updated.
- The ID map kept across loads, so a delta's references to rows remapped by the first load resolve (and G45-05's old-ID lookup).
- A conflict rule for records changed in SalesCompel since the base load (for example, a test edit during rehearsal), reported, never silently overwritten.
- `salescompel import reconcile` of a delta: the tenant matches base plus delta.

## Out of scope

- Two-way sync, and running SalesCompel and Salesforce side by side for longer than a cutover.

## Code areas

Likely to touch:

- `internal/load`, `internal/reconcile`, `internal/bundle`
- `internal/records` (load mode)
- `cmd/salescompel/import_load.go`, `cmd/salescompel/import_reconcile.go`
- `docs/migration/load.md`, `docs/migration/reconcile.md`
- `docs/compat/plan-84-delta-load.md`
- a migration if the load's state needs it

## Risks

- Updates and deletes in load mode meet derived values (roll-ups, opportunity totals, campaign counts) and, once Plans 65–71 land, automation. The design says which run during a delta load.

## Decisions needed

- The conflict rule for records changed on both sides.
- Whether deletions go to the recycle bin or are hard-deleted.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Follow the roadmap's plan shape (§1, "Every plan keeps the same shape"), starting with Task 1: observation.
3. Spec: `docs/superpowers/specs/YYYY-MM-DD-plan-84-delta-load-design.md`
4. Plan: `docs/superpowers/plans/YYYY-MM-DD-plan-84-delta-load.md`
5. OpenSpec change: `openspec/changes/plan-84-delta-load/`
6. Branch on your fork: `plan-84-delta-load`. The pull request says `Closes #<issue>`.
