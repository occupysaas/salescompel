# Plan 121 — Platform events in Apex

Issue: [#217](https://github.com/occupysaas/salescompel/issues/217)

## Track and dependencies

- **Track:** X — Apex (independent). It ignores the track's one-at-a-time rule and doesn't count toward it.
- **Size:** Short
- **Needs:** [Plan 111](plan-111-apex-triggers.md) ([#207](https://github.com/occupysaas/salescompel/issues/207)), [Plan 93](plan-93-event-bus-platform-events.md) ([#189](https://github.com/occupysaas/salescompel/issues/189))
- **Roadmap:** §5 item 6 ([#90](https://github.com/occupysaas/salescompel/issues/90)). Scheduled on 2026-12-21 by maintainer decision ([design](../superpowers/specs/2026-12-21-apex-paths-design.md)). It merges whenever it is ready and never holds up the first release.

## Why

Event-driven orgs publish events from Apex and handle them in triggers on `__e` objects.

## Scope

If anything here seems to need more, raise it under "Decisions needed" rather than widening the plan.

- `EventBus.publish` with publish behavior and results.
- After-insert triggers on platform event objects, with batch sizes, `setResumeCheckpoint` and retries (`EventBus.RetryableException`).
- Triggers on change events, once Plan 95 lands.

## Out of scope

- Pub/Sub and CometD delivery (Plans 94, 96).

## Code areas

Likely to touch:

- `internal/apex`, `internal/events`
- `docs/compat/plan-121-apex-platform-events.md`

## Keeping tests fast

See [AGENTS.md](../../AGENTS.md#keeping-tests-fast). For this plan:

- Run triggers directly on stored events, without waiting for the bus.
- Lower the batch size to test checkpoints, and use a fake clock for retries.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Follow the roadmap's plan shape (§1, "Every plan keeps the same shape"), starting with Task 1: observation.
3. Spec: `docs/superpowers/specs/YYYY-MM-DD-plan-121-apex-platform-events-design.md` (optional for a Short plan)
4. Plan: `docs/superpowers/plans/YYYY-MM-DD-plan-121-apex-platform-events.md`
5. OpenSpec change: `openspec/changes/plan-121-apex-platform-events/`
6. Branch on your fork: `plan-121-apex-platform-events`. The pull request says `Closes #<issue>`.
