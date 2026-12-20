# Tasks: plan-75-approval-processes

See the [implementation plan](../../../docs/superpowers/plans/2026-12-20-plan-75-approval-processes.md).

- [x] Write the design, the compatibility record and this change.
- [x] Add the approval tables, views, catalog objects and migration 0039.
- [x] Add the `internal/approval` package: parse, model and storage.
- [x] Deploy, check, destructively delete and retrieve approval processes.
- [x] Run requests: submit, approve, reject, recall, reassign; steps and actions.
- [x] Lock records in approval on every write path.
- [x] Serve `process/approvals` and the request objects with sharing.
- [x] Report approval processes in the dry run; skip history in extract and load.
- [x] Add the Approval History panel and Home's Items to Approve.
- [ ] Whole-branch review, every local check and the push.
