# Change: plan-87-delete-triggered-flows

## Why

A record-triggered flow can run when a record is deleted (start `triggerType` `RecordBeforeDelete`). Admins use it to clean up related records or to log deletions. Plan 69 kept these flows refused with `runtime-missing`, so an org that uses them can't activate them in SalesCompel.

## What Changes

Accept an `AutoLaunchedFlow` with a `RecordBeforeDelete` start at activation: object, entry conditions and trigger order as in Plan 68, a read-only `$Record`, and the elements of an after-save flow. Run the object's active before-delete flows in Plan 65's `before-delete-flows` stage on every delete path that runs it, in trigger order and system context, with their record elements writing through the save pipeline. Fail the delete, and roll back what the flows wrote, on a fault or limit. Log such failures with the new source `before-delete`. Stop reporting accepted delete flows as `flow-inactive` in the dry run. The [compatibility record](../../../docs/compat/plan-87-delete-triggered-flows.md) holds the sources, decisions D87-01…11 and gaps G87-01…10.

## Capabilities

### New Capabilities

- `delete-triggered-flows` activates and runs record-triggered flows before a record is deleted.

## Impact

Changes `internal/flow` (the start's rules), `internal/flow/run` (the type, the listing, a slot), `internal/records` (the slot option and a per-transaction mark), and adds migration `0037_flow_delete_source.sql`, one value in the `candidate/flowFailures` API description, one entry in the Setup source list and one message in each catalog. Custom Error in delete flows (Plan 86), undelete and merge triggers, and delete flows of cascade-deleted records stay out of scope.
