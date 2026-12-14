# Plan 63 — Roll-up summary fields

Issue: [#111](https://github.com/occupysaas/salescompel/issues/111)

## Track and dependencies

- **Track:** F — Formulas (independent). It ignores the track's one-at-a-time rule and doesn't count toward it.
- **Size:** Short
- **Needs:** none
- **Roadmap:** §5 item 1 ([#85](https://github.com/occupysaas/salescompel/issues/85)). Not in the first-release tiers: it merges whenever it is ready and never holds up the release.

## Why

Roll-up summary fields are stored but not calculated (`rollup-not-live`). They are common on master-detail objects, and SalesCompel already has one hand-written roll-up (opportunity amounts from line items) that shows where the recalculation hooks go.

## Scope

If anything here seems to need more, raise it under "Decisions needed" rather than widening the plan.

- `COUNT`, `SUM`, `MIN` and `MAX` roll-ups over master-detail children, with the documented filter criteria.
- Recalculation inside the child's transaction on create, update, delete, undelete and reparent, including bulk writes, with locking that avoids deadlocks on a shared parent.
- Recalculation when a roll-up is created or its definition changes, as a background job for large tables.
- Values served everywhere fields are read, read-only on writes, and calculated in describe.
- Deploy, retrieve and the admin UI for roll-up fields. The dry run stops reporting `rollup-not-live`.

## Out of scope

- Roll-ups over formula fields (they need Plan 61; record the gap if it hasn't merged).
- Roll-ups over lookup relationships, which Salesforce doesn't support natively.

## Code areas

Likely to touch:

- `internal/records` (hooks, `line_item.go` as the existing pattern), `internal/metadata`
- `internal/metadeploy`, `internal/dryrun`, `web/src/`
- `docs/compat/plan-63-rollup-summary-fields.md`
- a migration if storage changes (it takes its number at merge)

## Risks

- The reference trial org expires on 2027-01-03. Task 1 needs an org with this feature (a Developer Edition org has Flow and the declarative tools); if none is available, follow the documentation and log the gap.

## Decisions needed

- Whether the existing opportunity roll-up moves onto the general mechanism in this plan or later.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Follow the roadmap's plan shape (§1, "Every plan keeps the same shape"), starting with Task 1: observation.
3. Spec: `docs/superpowers/specs/YYYY-MM-DD-plan-63-rollup-summary-fields-design.md`
4. Plan: `docs/superpowers/plans/YYYY-MM-DD-plan-63-rollup-summary-fields.md`
5. OpenSpec change: `openspec/changes/plan-63-rollup-summary-fields/`
6. Branch on your fork: `plan-63-rollup-summary-fields`. The pull request says `Closes #<issue>`.
