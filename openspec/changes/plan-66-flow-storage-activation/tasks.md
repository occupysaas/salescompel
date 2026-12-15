# Tasks: plan-66-flow-storage-activation

See the [implementation plan](../../../docs/superpowers/plans/2026-12-14-plan-66-flow-storage-activation.md).

- [ ] Write the compatibility record and this change.
- [ ] Add the flow tables, their privileges and the migration of stored flows.
- [ ] Add the `internal/flow` package: parse, support check, versions and activation.
- [ ] Deploy `Flow` and `FlowDefinition` with versions and destructive changes.
- [ ] Retrieve and list flows.
- [ ] Serve `FlowDefinitionView` and `FlowVersionView` read-only with the required filter.
- [ ] Keep the views out of the recycle bin, reports, load, extract, reconcile and sharing.
- [ ] Serve `candidate/flows` and update the candidate API description.
- [ ] Add the Setup → Flows page.
- [ ] Name the support check's reasons in the dry run and cover `FlowDefinition`.
- [ ] Add the client and browser coverage, finish the record and close the change.
