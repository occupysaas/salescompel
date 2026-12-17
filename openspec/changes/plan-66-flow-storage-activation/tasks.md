# Tasks: plan-66-flow-storage-activation

See the [implementation plan](../../../docs/superpowers/plans/2026-12-14-plan-66-flow-storage-activation.md).

- [x] Write the compatibility record and this change.
- [x] Add the flow tables, their privileges and the migration of stored flows.
- [x] Add the `internal/flow` package: parse, support check, versions and activation.
- [x] Deploy `Flow` and `FlowDefinition` with versions and destructive changes.
- [x] Retrieve and list flows.
- [x] Serve `FlowDefinitionView` and `FlowVersionView` read-only with the required filter.
- [x] Keep the views out of the recycle bin, reports, load, extract, reconcile and sharing.
- [x] Serve `candidate/flows` and update the candidate API description.
- [x] Add the Setup → Flows page.
- [x] Name the support check's reasons in the dry run and cover `FlowDefinition`.
- [ ] Add the client and browser coverage, finish the record and close the change.
  Client and browser coverage are done and the record is finished; the review
  of the Flow-related release notes since Plan 62 is still open.
