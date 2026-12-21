# Change: plan-74-process-builder

## Why

Process Builder is retired, but older orgs still depend on its processes. Today
SalesCompel stores them and never runs them. The approved
[design](../../../docs/superpowers/specs/2026-12-19-plan-74-process-builder-design.md)
and [implementation plan](../../../docs/superpowers/plans/2026-12-19-plan-74-process-builder.md)
define the scope; the [compatibility record](../../../docs/compat/plan-74-process-builder.md)
holds the observed behavior this package restates.

## What Changes

- Activation accepts processes whose every element can run, and refuses any
  other with all its reasons.
- Active processes run in the save's `processes` stage, with the repeat option.
- Processes launch flows and invocable processes.
- Scheduled actions are queued, cancelled, re-timed and run by the scheduler.

## Capabilities

### Modified Capabilities

- `flows`: processes, their scheduled actions, and how Setup and the dry run
  show them.
