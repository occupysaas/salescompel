# Change: plan-75-approval-processes

## Why

A deployed `ApprovalProcess` file is one stored row today: nobody can submit a record, nothing locks it, and nothing tells an administrator that the process doesn't run. Orgs moving to SalesCompel use approvals for discounts and deals, so a process must run where Salesforce runs it, and one SalesCompel can't run must never look active.

## What Changes

Parse deployed processes into `sc_setup.approval_processes` and serve them as the read-only `ProcessDefinition` object. Run requests through the REST `process/approvals` resource (submit, approve, reject, recall), with steps, approvers, entry criteria and their actions through the workflow engine. Lock records in approval on every write path. Serve `ProcessInstance`, its steps, work items and history through SOQL with the target record's sharing, and let an approver or admin reassign a work item. Add the dry-run reasons, the record page's Approval History panel with its buttons, and Home's Items to Approve. The [compatibility record](../../../docs/compat/plan-75-approval-processes.md) holds the sources, decisions D75-01…13 and gaps G75-01…10.

## Capabilities

### New Capabilities

- `approval-processes` stores approval processes, activates one only when it can run, and runs approval requests with their record locks.

## Impact

Adds migration 0039 (the process and request tables, their views and the five catalog objects), the `internal/approval` package, a Metadata API applier and destructive handler for `ApprovalProcess`, the request runtime and record locks in `internal/records`, the `process/approvals` route and API description, dry-run codes, the app panel and Home list, and the skip lists of extract and load. Queues, the hierarchy field, delegates, approval emails and `ProcessInstanceNode` stay out of scope.
