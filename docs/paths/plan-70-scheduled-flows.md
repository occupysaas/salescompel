# Plan 70 — Scheduled paths and schedule-triggered flows

Issue: [#118](https://github.com/occupysaas/salescompel/issues/118)

## Track and dependencies

- **Track:** G — Order of execution and Flow. Only one non-independent item in this track is in progress at a time.
- **Size:** Short
- **Needs:** [Plan 69](plan-69-after-save-flows.md)
- **Roadmap:** §5 item 2 ([#86](https://github.com/occupysaas/salescompel/issues/86)). Not in the first-release tiers: it merges whenever it is ready and never holds up the release.

## Why

Reminders and follow-ups ("three days after close date") use scheduled paths on record-triggered flows, and nightly jobs use schedule-triggered flows. Both need a durable scheduler.

## Scope

If anything here seems to need more, raise it under "Decisions needed" rather than widening the plan.

- Scheduled paths: time offsets from a date field or from the trigger, re-evaluation when the record changes, and cancellation when it no longer meets the condition.
- Schedule-triggered flows (once, daily, weekly) over a set of records.
- A durable scheduler that survives restarts, built on the job table Plan 32 designed for this (roadmap §6).
- Pending and failed scheduled work visible in the app.

## Out of scope

- Time-dependent Workflow Rule actions (Plan 73 reuses this scheduler).

## Code areas

Likely to touch:

- `internal/flow`, `internal/bulk` (job table), a scheduler worker
- `web/src/`
- `docs/compat/plan-70-scheduled-flows.md`
- a migration if storage changes (it takes its number at merge)

## Risks

- The reference trial org expires on 2027-01-03. Task 1 needs an org with this feature (a Developer Edition org has Flow and the declarative tools); if none is available, follow the documentation and log the gap.

## Decisions needed

- Time zone and clock rules for schedules, and what happens to work that comes due while the server is down.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Follow the roadmap's plan shape (§1, "Every plan keeps the same shape"), starting with Task 1: observation.
3. Spec: `docs/superpowers/specs/YYYY-MM-DD-plan-70-scheduled-flows-design.md`
4. Plan: `docs/superpowers/plans/YYYY-MM-DD-plan-70-scheduled-flows.md`
5. OpenSpec change: `openspec/changes/plan-70-scheduled-flows/`
6. Branch on your fork: `plan-70-scheduled-flows`. The pull request says `Closes #<issue>`.
