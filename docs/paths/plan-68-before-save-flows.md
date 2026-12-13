# Plan 68 — Before-save record-triggered flows

Issue: [#116](https://github.com/occupysaas/salescompel/issues/116)

## Track and dependencies

- **Track:** G — Order of execution and Flow. Only one non-independent item in this track is in progress at a time.
- **Size:** Short
- **Needs:** [Plan 65](plan-65-order-of-execution.md), [Plan 67](plan-67-flow-runtime.md)
- **Roadmap:** §5 item 2 ([#86](https://github.com/occupysaas/salescompel/issues/86)). Not in the first-release tiers: it merges whenever it is ready and never holds up the release.

## Why

Fast field updates (before-save flows) are the most common record-triggered flows, because Salesforce recommends them for setting fields on the record being saved.

## Scope

If anything here seems to need more, raise it under "Decisions needed" rather than widening the plan.

- Record-triggered flows that run before save on create, update, or both, with entry conditions and "only when a record is updated to meet the condition".
- `$Record` and `$Record__Prior`, and the documented limits on what a before-save flow may do.
- Running in Plan 65's before-save slot, in the documented order among several flows (trigger order, then name).
- Every write path, including bulk writes of many records in one transaction.

## Out of scope

- After-save flows (Plan 69).

## Code areas

Likely to touch:

- `internal/flow`, `internal/records`
- `docs/compat/plan-68-before-save-flows.md`
- a migration if storage changes (it takes its number at merge)

## Risks

- The reference trial org expires on 2027-01-03. Task 1 needs an org with this feature (a Developer Edition org has Flow and the declarative tools); if none is available, follow the documentation and log the gap.

## Decisions needed

- None known.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Follow the roadmap's plan shape (§1, "Every plan keeps the same shape"), starting with Task 1: observation.
3. Spec: `docs/superpowers/specs/YYYY-MM-DD-plan-68-before-save-flows-design.md`
4. Plan: `docs/superpowers/plans/YYYY-MM-DD-plan-68-before-save-flows.md`
5. OpenSpec change: `openspec/changes/plan-68-before-save-flows/`
6. Branch on your fork: `plan-68-before-save-flows`. The pull request says `Closes #<issue>`.
