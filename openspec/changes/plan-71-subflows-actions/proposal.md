# Change: plan-71-subflows-actions

## Why

Real flows call other flows and send email, and admins need to see why a
flow failed. Today a flow with a Subflow or Action element can't be
activated, and only scheduled work shows its failures. The approved
[design](../../../docs/superpowers/specs/2026-12-18-plan-71-subflows-actions-design.md)
and [implementation plan](../../../docs/superpowers/plans/2026-12-18-plan-71-subflows-actions.md)
define the scope; the [compatibility record](../../../docs/compat/plan-71-subflows-actions.md)
holds the observed behavior this package restates.

## What Changes

- Activation accepts Subflow elements and the Send Email action, and refuses
  every other action type by name.
- A subflow runs as a nested batch on its parent's transaction and limits.
- Send Email queues mail with the flow's transaction; mail workers in
  `serve` send it after the commit.
- Every unhandled flow failure is logged outside its transaction, listed in
  Setup, and reported by email.

## Capabilities

### Modified Capabilities

- `flows`: subflows, Send Email, the run log and flow error emails.
