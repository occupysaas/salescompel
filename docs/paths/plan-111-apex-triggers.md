# Plan 111 — Apex triggers in the order of execution

Issue: [#207](https://github.com/occupysaas/salescompel/issues/207)

## Track and dependencies

- **Track:** X — Apex
- **Size:** Full (needs its own design first)
- **Needs:** [Plan 110](plan-110-apex-database.md) ([#206](https://github.com/occupysaas/salescompel/issues/206))
- **Roadmap:** §5 item 6 ([#90](https://github.com/occupysaas/salescompel/issues/90)). Scheduled on 2026-12-21 by maintainer decision ([design](../superpowers/specs/2026-12-21-apex-paths-design.md)). It merges whenever it is ready and never holds up the first release.

## Why

Triggers are the most common Apex in real orgs. They run inside every save, in the order Plan 65 set up.

## Scope

If anything here seems to need more, raise it under "Decisions needed" rather than widening the plan.

- Before and after triggers for insert, update, delete and undelete, in their Plan 65 stages, on every write path.
- `Trigger.new`, `Trigger.old`, the maps, `isExecuting` and the other context variables, and changes to `Trigger.new` in before triggers.
- `addError` on records and fields, with partial success where the entry point allows it.
- Recursion through DML in triggers, and the interaction with flows, workflow field updates and roll-ups.

## Out of scope

- Triggers on platform events (Plan 121).

## Code areas

Likely to touch:

- `internal/records`, `internal/apex`
- `docs/compat/plan-111-apex-triggers.md`

## Risks

- Every write path must run triggers in the same place; a missed one is a silent difference.

## Decisions needed

- How many records a trigger sees per call on each entry point (the 200-record chunking).

## Keeping tests fast

See [AGENTS.md](../../AGENTS.md#keeping-tests-fast). For this plan:

- Every write path must be checked. Deploy one trigger that records its context, and run all the paths as a table on one tenant.
- Context variables and `addError` rules run against the fake host from Plan 110.
- Reuse Plan 65's order-of-execution fixture instead of building another.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Follow the roadmap's plan shape (§1, "Every plan keeps the same shape"), starting with Task 1: observation.
3. Spec: `docs/superpowers/specs/YYYY-MM-DD-plan-111-apex-triggers-design.md`
4. Plan: `docs/superpowers/plans/YYYY-MM-DD-plan-111-apex-triggers.md`
5. OpenSpec change: `openspec/changes/plan-111-apex-triggers/`
6. Branch on your fork: `plan-111-apex-triggers`. The pull request says `Closes #<issue>`.
