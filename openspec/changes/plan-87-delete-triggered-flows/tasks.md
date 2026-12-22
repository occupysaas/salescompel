# Tasks: plan-87-delete-triggered-flows

See the [implementation plan](../../../docs/superpowers/plans/2026-12-19-plan-87-delete-triggered-flows.md).

- [x] Read the public pages and write the compatibility record and this change.
- [x] Accept a `RecordBeforeDelete` start in the flow checker, with a read-only `$Record`.
- [x] Run active before-delete flows in the `before-delete-flows` stage and fail the delete on a fault.
- [x] Add the failure source `before-delete` (migration, API description, Setup, catalogs).
- [x] Report accepted delete flows as supported in the dry run.
- [x] Run the local checks and an independent review.
