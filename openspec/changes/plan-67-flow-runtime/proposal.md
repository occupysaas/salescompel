# Change: plan-67-flow-runtime

## Why

Plan 66 stores flows but nothing can run one, so activation refuses every
flow. Plans 68–72 (record-triggered, scheduled and screen flows, subflows)
need one interpreter to call. The approved
[design](../../../docs/superpowers/specs/2026-12-16-plan-67-flow-runtime-design.md)
and [implementation plan](../../../docs/superpowers/plans/2026-12-16-plan-67-flow-runtime.md)
define the scope; the [compatibility record](../../../docs/compat/plan-67-flow-runtime.md)
holds the observed behavior this package restates.

## What Changes

- A checker that reads a stored flow version and refuses, element by element
  and option by option, what the runtime can't run; activation uses it with
  the tenant's catalog.
- An interpreter for autolaunched flows: variables, constants, formulas, text
  templates, assignments, decisions, loops, Get/Create/Update/Delete Records,
  fault paths and run modes.
- Interviews of one call run together in one transaction; record elements
  run once per group of interviews (bulkification) and count against the
  Plan 65 limits.
- `GET/POST /services/data/v65.0/actions/custom/flow/...`: list, describe and
  invoke active autolaunched flows.

## Capabilities

### New Capabilities

- `flows`: running autolaunched flows.

### Modified Capabilities

- `records`: batch automation writes, limit reservations and a
  system-with-sharing mode.
- `formula`: flow merge fields.
