# Spec: approval-processes

## ADDED Requirements

### Requirement: Store approval processes and activate only what runs

`ApprovalProcess` SHALL deploy, retrieve and delete through the Metadata API. A file S1 marks invalid, or one naming a workflow action the object lacks, SHALL fail. A declared-active process SHALL be stored active only when every step has an approver SalesCompel can assign, its criteria can be evaluated and the users, roles and groups it names exist; otherwise it SHALL be stored inactive with a `Warning` naming each reason. Once a process has been active, a change to its steps' names, order, reject or skip behavior SHALL fail. A process with requests SHALL NOT be deleted.

#### Scenario: a process with only a queue approver

- **WHEN** a process declared active whose only step approver is a queue is deployed
- **THEN** the deploy succeeds with a `Warning` naming `approval-approver-unsupported`, and `ProcessDefinition.State` is `Inactive`.

### Requirement: Run approval requests

`POST process/approvals` SHALL submit a record to the first active process whose entry criteria it meets (or the named one), assign the first step's approvers and run the initial actions; approve and reject SHALL be answered by the work item's actor or an admin; recall SHALL be done by an admin or, when allowed, the submitter. Each request SHALL succeed or fail alone. `Unanimous`, `FirstResponse`, `ifCriteriaNotMet` and `BackToPrevious` SHALL behave as S1 states, and the final actions and locks SHALL apply.

#### Scenario: two steps, a rejection back to the previous step

- **WHEN** a record is submitted, approved by the manager, rejected by one of two unanimous directors and approved again
- **THEN** the request returns to the manager, and after both directors approve its status is `Approved` and the final field update has run.

### Requirement: Lock records in approval

While a locked request exists, an update or delete of its record SHALL fail with `ENTITY_IS_LOCKED` on every write path, including delete cascades, except for admins and, under `AdminOrCurrentApprover`, the current approver.

#### Scenario: the owner edits a pending record

- **WHEN** the owner of a record in approval updates it
- **THEN** the update fails with `400 ENTITY_IS_LOCKED` and an admin's update succeeds.

### Requirement: Read approval history with the record's sharing

`ProcessInstance`, `ProcessInstanceStep`, `ProcessInstanceWorkitem` and `ProcessInstanceHistory` SHALL return only rows whose target record the caller can read.

#### Scenario: an outsider

- **WHEN** a user who can't read a record queries its approval requests
- **THEN** no rows are returned.
