# Plan 75 — Approval processes: implementation plan

Design: [the Plan 75 spec](../specs/2026-12-20-plan-75-approval-processes-design.md).
Record: [docs/compat/plan-75-approval-processes.md](../../compat/plan-75-approval-processes.md).
Branch: `plan-75-approval-processes`. Issue: #123.

Each task ends with its focused tests passing; the last task runs every local check.

1. **Record and change.** Read the public sources (S1–S4), write the record and the OpenSpec change.
2. **Storage.** Migration 0039: `approval_processes`, `process_instance_rows`, `process_instance_step_rows`, `process_instance_workitem_rows`, the security-invoker views, the five catalog objects for every tenant; runtime grants; the setup-object seeds and prefixes. Tests: `internal/migration`, `internal/metadata`.
3. **Package.** `internal/approval`: `Parse` with S1's refusals, the model, `Put`/`Get`/`Load`/`Delete`. Tests: `internal/approval`.
4. **Deploy.** The `ApprovalProcess` applier (refusals, reasons, inactive storage, the shape rule), the destructive handler, retrieve, deploy order after workflow files. Tests: `internal/metadeploy`.
5. **Runtime.** `records.Tx.ProcessApproval`: submit, approve, reject, recall; steps, approvers, criteria, actions through the workflow engine; reassignment by `ActorId` update. Locks on update, delete and delete cascades.
6. **API.** `GET`/`POST process/approvals`, the root resource, sharing of the request objects, policy. Tests: `internal/platform` (`TestApproval*`), access matrix, OpenAPI and the Node inventory.
7. **Dry run, extract, load.** Codes `approval-users-missing`, `approval-action-not-run`, `approval-approver-unsupported`, `approval-submitter-unsupported`; skip lists. Tests: `internal/dryrun`, `internal/extract`.
8. **App.** The Approval History panel with Submit, Approve, Reject and Recall (comment modal per `docs/ui-ux.md`), Home's Items to Approve, five catalogs. Tests: `web/test/approvals.test.ts`.
9. **Finish.** Compatibility page and paths; vet, gofmt, file size, test names, migration order, DCO, the CI core list with `-race`, web, Node and the offline lab check; push and open the pull request.
