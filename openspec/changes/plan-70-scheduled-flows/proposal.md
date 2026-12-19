# Change: plan-70-scheduled-flows

## Why

Small orgs automate reminders and follow-ups with scheduled paths ("a task
three days after Close Date") and housekeeping with schedule-triggered
flows. Plan 69 runs after-save flows but refuses their scheduled paths, and
schedule-triggered flows aren't accepted at all, so an org that moves here
loses that work. The approved
[design](../../../docs/superpowers/specs/2026-12-18-plan-70-scheduled-flows-design.md)
and [implementation plan](../../../docs/superpowers/plans/2026-12-18-plan-70-scheduled-flows.md)
define the scope; the [compatibility record](../../../docs/compat/plan-70-scheduled-flows.md)
holds the observed behavior this package restates.

## What Changes

- Activation accepts scheduled paths on after-save flows (D70-01a) and
  schedule-triggered flows with Once, Daily and Weekly schedules.
- A save queues scheduled-path and async-path items in its own transaction;
  later updates cancel or re-time them, and a delete removes them.
- Scheduler workers in `serve` claim due items with leases, run them in
  batches through the flow runtime, retry failed interviews, and run
  schedule-triggered flows over their matching records.
- The flow's Setup page lists pending and failed scheduled work.

## Capabilities

### Modified Capabilities

- `flows`: scheduled paths and schedule-triggered flows.
