# Plan 97 — Platform-event-triggered flows and processes

Issue: [#193](https://github.com/occupysaas/salescompel/issues/193)

## Track and dependencies

- **Track:** V — Events (independent). It ignores the track's one-at-a-time rule and doesn't count toward it.
- **Size:** Short
- **Needs:** [Plan 93](plan-93-event-bus-platform-events.md) ([#189](https://github.com/occupysaas/salescompel/issues/189))
- **Roadmap:** §5 item 8 ([#92](https://github.com/occupysaas/salescompel/issues/92)). Scheduled on 2026-12-21 by maintainer decision ([design](../superpowers/specs/2026-12-21-integration-paths-design.md)). It merges whenever it is ready and never holds up the first release.

## Why

Automation often starts from a platform event rather than a record change. Processes started by a platform event don't run today (G74-06).

## Scope

If anything here seems to need more, raise it under "Decisions needed" rather than widening the plan.

- Platform-event-triggered flows, activated and run by the Plan 67 runtime as the Automated Process user.
- Process Builder processes started by a platform event.
- Resume of a flow paused on a platform event, where Plan 72's pause design allows.

## Out of scope

- Apex triggers on events (roadmap item 6).

## Code areas

Likely to touch:

- `internal/flow`, `internal/events`
- `docs/compat/plan-97-event-triggered-automation.md`

## Risks

- Event-triggered runs happen outside the publisher's transaction; failures need the flow error log and email (Plan 71).

## Decisions needed

- Batch size and retry behavior for event-triggered runs.

## Keeping tests fast

See [AGENTS.md](../../AGENTS.md#keeping-tests-fast). For this plan:

- Start runs directly from a stored event, without waiting for the bus's poll interval.
- The Flow runtime has its own tests. Cover only what an event trigger adds: the user, the batch, the transaction and the error log.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Follow the roadmap's plan shape (§1, "Every plan keeps the same shape"), starting with Task 1: observation.
3. Spec: `docs/superpowers/specs/YYYY-MM-DD-plan-97-event-triggered-automation-design.md` (optional for a Short plan)
4. Plan: `docs/superpowers/plans/YYYY-MM-DD-plan-97-event-triggered-automation.md`
5. OpenSpec change: `openspec/changes/plan-97-event-triggered-automation/`
6. Branch on your fork: `plan-97-event-triggered-automation`. The pull request says `Closes #<issue>`.
