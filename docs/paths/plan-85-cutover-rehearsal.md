# Plan 85 — Cutover rehearsal

Issue: [#147](https://github.com/occupysaas/salescompel/issues/147)

## Track and dependencies

- **Track:** D — Data in and out
- **Size:** Short
- **Needs:** [Plan 84](plan-84-delta-load.md) ([#146](https://github.com/occupysaas/salescompel/issues/146))
- **Roadmap:** §5 item 5 ([#89](https://github.com/occupysaas/salescompel/issues/89)). Scheduled on 2026-12-15 by maintainer decision ([design](../superpowers/specs/2026-12-15-sales-cutover-paths-design.md)). It merges whenever it is ready and never holds up the first release.

## Why

Teams need to know, before the real weekend, how long a cutover takes and what will go wrong. A rehearsal runs the whole sequence into a staging tenant and reports it, so the real cutover is a repeat, not a first try.

## Scope

If anything here seems to need more, raise it under "Decisions needed" rather than widening the plan.

- `salescompel cutover rehearse`: extract (or take bundles), dry run, load into a staging tenant, delta extract and load, reconcile, timing each step, into one report.
- The report: blockers, timings per step and per object, the projected freeze window, differences and the commands for the real run.
- A cutover checklist in `docs/migration/` that the report fills in: freeze, final delta, users, clients, rollback point.
- Cleaning up the staging tenant.

## Out of scope

- Automating the real cutover beyond the commands the report prints.

## Code areas

Likely to touch:

- `cmd/salescompel` (a new command), `internal/extract`, `internal/load`, `internal/reconcile`, `internal/dryrun`
- `docs/migration/`, `docs/migrating-from-salesforce.md`
- `docs/compat/plan-85-cutover-rehearsal.md`

## Risks

- A rehearsal's timing depends on the machine and the org; the report states it as measured on that run, never as a promise, and no test may check elapsed time (AGENTS.md, Timing in tests).

## Decisions needed

- Whether the rehearsal needs a second SalesCompel server or a second tenant on the same one.

## Keeping tests fast

See [AGENTS.md](../../AGENTS.md#keeping-tests-fast). For this plan:

- Load one staging tenant once and run the report, difference and cleanup checks as subtests on it. Many of the existing reconcile tests load their own and take 10 to 17 seconds each.
- Test the report's timings and freeze-window projection from made-up step times, without running the steps.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Follow the roadmap's plan shape (§1, "Every plan keeps the same shape"), starting with Task 1: observation.
3. Spec: `docs/superpowers/specs/YYYY-MM-DD-plan-85-cutover-rehearsal-design.md` (optional for a Short plan)
4. Plan: `docs/superpowers/plans/YYYY-MM-DD-plan-85-cutover-rehearsal.md`
5. OpenSpec change: `openspec/changes/plan-85-cutover-rehearsal/`
6. Branch on your fork: `plan-85-cutover-rehearsal`. The pull request says `Closes #<issue>`.
