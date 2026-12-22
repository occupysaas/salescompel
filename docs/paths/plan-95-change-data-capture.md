# Plan 95 — Change Data Capture

Issue: [#191](https://github.com/occupysaas/salescompel/issues/191)

## Track and dependencies

- **Track:** V — Events (independent). It ignores the track's one-at-a-time rule and doesn't count toward it.
- **Size:** Short
- **Needs:** [Plan 93](plan-93-event-bus-platform-events.md) ([#189](https://github.com/occupysaas/salescompel/issues/189))
- **Roadmap:** §5 item 8 ([#92](https://github.com/occupysaas/salescompel/issues/92)). Scheduled on 2026-12-21 by maintainer decision ([design](../superpowers/specs/2026-12-21-integration-paths-design.md)). It merges whenever it is ready and never holds up the first release.

## Why

Integrations that mirror Salesforce data into a warehouse or another system subscribe to change events instead of polling.

## Scope

If anything here seems to need more, raise it under "Decisions needed" rather than widening the plan.

- Change events published from the one record service for create, update, delete and undelete, with the `ChangeEventHeader`.
- Entity selection as a setting, and the standard channels (`/data/ChangeEvents` and per object).
- Gap and overflow events where a change can't be described field by field.

## Out of scope

- Enriched fields and custom channels, unless small.

## Code areas

Likely to touch:

- `internal/records`, `internal/events`
- `docs/compat/plan-95-change-data-capture.md`

## Risks

- Every write path must emit exactly one change event after commit; a missed path is a silent data loss for subscribers.

## Decisions needed

- Which objects support change events in the first cut.

## Keeping tests fast

See [AGENTS.md](../../AGENTS.md#keeping-tests-fast). For this plan:

- Every write path needs a check. Make it one table of paths on one tenant, reading the events after each write, not one tenant per path.
- Build the `ChangeEventHeader` and gap events in tests without a database.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Follow the roadmap's plan shape (§1, "Every plan keeps the same shape"), starting with Task 1: observation.
3. Spec: `docs/superpowers/specs/YYYY-MM-DD-plan-95-change-data-capture-design.md` (optional for a Short plan)
4. Plan: `docs/superpowers/plans/YYYY-MM-DD-plan-95-change-data-capture.md`
5. OpenSpec change: `openspec/changes/plan-95-change-data-capture/`
6. Branch on your fork: `plan-95-change-data-capture`. The pull request says `Closes #<issue>`.
