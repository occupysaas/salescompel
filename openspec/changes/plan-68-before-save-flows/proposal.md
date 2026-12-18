# Change: plan-68-before-save-flows

## Why

Fast field updates are the record-triggered flows admins write most. Plan 67
runs autolaunched flows but activation still refuses record-triggered ones,
so an org that moves here loses them. The approved
[design](../../../docs/superpowers/specs/2026-12-17-plan-68-before-save-flows-design.md)
and [implementation plan](../../../docs/superpowers/plans/2026-12-17-plan-68-before-save-flows.md)
define the scope; the [compatibility record](../../../docs/compat/plan-68-before-save-flows.md)
holds the observed behavior this package restates.

## What Changes

- Activation accepts AutoLaunchedFlow with a RecordBeforeSave start and
  refuses the elements and options a before-save flow can't use.
- `$Record` and `$Record__Prior`, `IsChanged`, `ISCHANGED`, `PRIORVALUE` and
  `ISNEW` in record-triggered flows.
- Active before-save flows run in Plan 65's before-save-flows stage on
  create and update, on every write path that runs that stage, in trigger
  order, with entry conditions, writing their `$Record` changes with the save.
- A Get Records element is charged one query per chunk, depth, flow version
  and element.

## Capabilities

### Modified Capabilities

- `flows`: record-triggered before-save flows.
