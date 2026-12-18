# Change: plan-69-after-save-flows

## Why

After-save flows do the follow-up work small orgs automate most: a renewal
task when an Opportunity closes, an update to open Cases when an Account
changes owner. Plan 68 runs before-save flows; activation still refuses
after-save ones, so an org that moves here loses them. The approved
[design](../../../docs/superpowers/specs/2026-12-17-plan-69-after-save-flows-design.md)
and [implementation plan](../../../docs/superpowers/plans/2026-12-17-plan-69-after-save-flows.md)
define the scope; the [compatibility record](../../../docs/compat/plan-69-after-save-flows.md)
holds the observed behavior this package restates.

## What Changes

- Activation accepts AutoLaunchedFlow with a RecordAfterSave start and its
  record elements, including assignments to `$Record` and Update Records on
  `$Record`; scheduled paths and delete-triggered flows stay refused.
- Active after-save flows run in Plan 65's after-save-flows stage on create
  and update, on every write path that runs that stage, in trigger order,
  with entry conditions, in system context.
- Create, Update and Delete Records elements are charged one DML statement
  per chunk, depth, flow version and element; rows count for every record.
- A record's second or later save in one transaction skips its
  record-triggered flows and the stages from assignment rules through
  roll-ups.
- The dry run reports `flow-inactive` only for flows the runtime refuses.

## Capabilities

### Modified Capabilities

- `flows`: record-triggered after-save flows.
