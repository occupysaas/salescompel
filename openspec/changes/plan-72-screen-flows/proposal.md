# Change: plan-72-screen-flows

## Why

Screen flows are guided forms that people run from a record page or a link.
Today SalesCompel stores them but refuses to activate them. The approved
[design](../../../docs/superpowers/specs/2026-12-19-plan-72-screen-flows-design.md)
and [implementation plan](../../../docs/superpowers/plans/2026-12-19-plan-72-screen-flows.md)
define the scope; the [compatibility record](../../../docs/compat/plan-72-screen-flows.md)
holds the observed behavior this package restates.

## What Changes

- Activation accepts screen flows with the common fields and choices, and
  refuses every other component by name.
- A screen flow runs one step at a time. Each step commits its record changes
  together with the saved run.
- A person can pause a run, find it in Paused flows and resume it.
- The app runs flows in a window, from a "Run flow" menu or a link.

## Capabilities

### Modified Capabilities

- `flows`: screen flows, their saved runs and their API.
