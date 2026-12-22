# Plan 118 — Invocable Apex and Apex actions

Issue: [#214](https://github.com/occupysaas/salescompel/issues/214)

## Track and dependencies

- **Track:** X — Apex (independent). It ignores the track's one-at-a-time rule and doesn't count toward it.
- **Size:** Short
- **Needs:** [Plan 110](plan-110-apex-database.md) ([#206](https://github.com/occupysaas/salescompel/issues/206))
- **Roadmap:** §5 item 6 ([#90](https://github.com/occupysaas/salescompel/issues/90)). Scheduled on 2026-12-21 by maintainer decision ([design](../superpowers/specs/2026-12-21-apex-paths-design.md)). It merges whenever it is ready and never holds up the first release.

## Why

Flows and processes call Apex through `@InvocableMethod`. Flow actions of type Apex are refused today.

## Scope

If anything here seems to need more, raise it under "Decisions needed" rather than widening the plan.

- `@InvocableMethod` and `@InvocableVariable`, called from flows, processes and `/actions/custom/apex`.
- Apex-defined types in flows.
- Bulk calls and per-interview errors, as Plan 71 handles other actions.

## Out of scope

- `@AuraEnabled` (roadmap item 11).

## Code areas

Likely to touch:

- `internal/apex`, `internal/flow`, `internal/platform`
- `docs/compat/plan-118-apex-invocable.md`

## Keeping tests fast

See [AGENTS.md](../../AGENTS.md#keeping-tests-fast). For this plan:

- Mapping between flow values and Apex types runs without a database.
- One tenant and one deployed class serve the flow, process and REST callers as subtests.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Follow the roadmap's plan shape (§1, "Every plan keeps the same shape"), starting with Task 1: observation.
3. Spec: `docs/superpowers/specs/YYYY-MM-DD-plan-118-apex-invocable-design.md` (optional for a Short plan)
4. Plan: `docs/superpowers/plans/YYYY-MM-DD-plan-118-apex-invocable.md`
5. OpenSpec change: `openspec/changes/plan-118-apex-invocable/`
6. Branch on your fork: `plan-118-apex-invocable`. The pull request says `Closes #<issue>`.
