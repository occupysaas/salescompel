# Plan 75 — Approval processes: design

Brief: [plan-75](../../paths/plan-75-approval-processes.md). Record, with
sources, decisions (D75-NN) and gaps (G75-NN):
[plan-75-approval-processes.md](../../compat/plan-75-approval-processes.md).

No org with approval processes was available, so Task 1 is the public
documentation only (Metadata API `ApprovalProcess`, REST `process/approvals`,
SOAP `process()`, and the object reference pages for `ProcessInstance`,
`ProcessInstanceStep`, `ProcessInstanceWorkitem`, `ProcessInstanceHistory`
and `ProcessDefinition`). Every behaviour the pages don't state is marked
"assumed" in the record.

## What a user can do

1. An admin deploys an `ApprovalProcess` file (`approvalProcesses/Object.Name.approvalProcess`).
   Deploy parses and checks it, stores the file for retrieve, and registers a
   `ProcessDefinition`.
2. A user submits a record: the app's **Submit for Approval** button, or
   `POST /services/data/vXX.X/process/approvals` with `actionType: Submit`.
   The first active process of the record's object whose entry criteria the
   record meets, in `processOrder`, takes it; or the one the request names.
3. The record is locked. Pending work items go to the step's approvers.
4. An approver approves or rejects (app, or the same resource with the work
   item's ID). The process moves through its steps and ends Approved or
   Rejected, running the actions each point names.
5. The submitter (when `allowRecall`) or an admin recalls the request
   (`actionType: Removed`). An admin or the current approver reassigns a work
   item (update of `ProcessInstanceWorkitem.ActorId`).
6. Everyone who can read the record reads its approval history: SOQL on
   `ProcessInstance` and its `Steps`, `Workitems` and `StepsAndWorkitems`, and
   the **Approval History** panel on the record page. Home lists the items
   waiting for the user.

## Definitions

`sc_setup.approval_processes` holds one row per deployed process: ID (prefix
`04a`), object, developer name, label, description, active, `processOrder`,
record editability, who deployed it. The parsed steps, submitters, criteria
and actions are read from the stored file (`sc_setup.metadata_components`)
when a request needs them, by the new `internal/approval` package; the file
is the one source of truth and retrieve returns it unchanged.

`ProcessDefinition` is a read-only setup object over that table: `Name`
(label), `DeveloperName`, `Description`, `TableEnumOrId` (object), `State`
(`Active`/`Inactive`), `LockType` (`Admin` for AdminOnly, `Workitem` for
AdminOrCurrentApprover, assumed), `Type` (`Approval`).

Files deployed before this plan stay stored and are not definitions until
deployed again (D75-02).

### Deploy checks

Refused (the deploy fails):

- malformed XML, a missing `label` or `recordEditability`, an unknown object,
  more than 30 steps or 25 approvers in a step, a step without a name or
  label, two steps with one name;
- `ifCriteriaNotMet` `RejectRecord` on a later step, `rejectBehavior` on the
  first step, an unknown enum value;
- entry criteria with both a formula and criteria items, a formula that does
  not compile, a criterion the workflow engine can't evaluate;
- an action that names no workflow action of the object (Plan 73 stores
  them);
- once a process has been active, a change of its steps' number, order,
  names, reject behaviour or `ifCriteriaNotMet` (D75-04).

Accepted with a warning (the process deploys; the part does nothing):

- approver types `queue` and `userHierarchyField` (no queues, no
  `User.ManagerId` yet): a step that only has those cannot be reached, so a
  process that has one is stored **inactive** (D75-05);
- submitter types for portals and partners (match nobody);
- `Alert` (no email is sent, as in Plan 73), `OutboundMessage` and other
  action types (not run);
- `emailTemplate`, `postTemplate`, `enableMobileDeviceAccess`,
  `allowDelegate`, `approvalPageFields`, `showApprovalHistory`: stored only.

Destructive changes delete the file and the definition, refused while the
process has a pending request (assumed).

## Requests and their state

Three record tables in the tenant's `public` schema, read through SOQL as
read-only objects (D75-06):

| Object | Prefix | Rows |
|---|---|---|
| `ProcessInstance` | `04g` | one per submission |
| `ProcessInstanceStep` | `04h` (assumed) | one per action taken: Started on submit, then Approved, Rejected, Removed, Reassigned, NoResponse |
| `ProcessInstanceWorkitem` | `04i` | one per pending approver; deleted when answered |

`ProcessInstanceHistory` is a view over steps and work items (`IsPending`
true for work items). `ProcessInstanceNode` and `ProcessNode` are not
modelled (G75-03).

`ProcessInstance` has `ProcessDefinitionId`, `TargetObjectId` (polymorphic),
`Status`, `SubmittedById`, `LastActorId`, `CompletedDate`, `ElapsedTimeIn*`
(calculated on read), and the audit fields. It also keeps, hidden from the
API, the current step index, the step a `BackToPrevious` returns to, and
whether the record is locked.

### Submit

1. The record must exist and be readable by the caller; it must not have a
   pending instance (`ALREADY_IN_PROCESS`).
2. The process: the named one (by developer name or ID, same object, active),
   or the first active one in `processOrder` whose entry criteria match.
   `skipEntryCriteria` applies only with a named process. None:
   `NO_APPLICABLE_PROCESS`.
3. The submitter (`contextActorId`, else the caller) must be an allowed
   submitter: `owner`, `creator`, `user`, `allInternalUsers`, `role`,
   `roleSubordinates`, `roleSubordinatesInternal`, `group` (Plan 34's
   principals). A `contextActorId` other than the caller needs Modify All Data
   (assumed). Otherwise `NO_APPLICABLE_PROCESS` (assumed code).
4. Insert the instance (Pending, locked) and a Started step for the
   submitter; run the initial submission actions; enter the first step.

### Entering a step

Starting at step *i*: if its entry criteria fail, `ifCriteriaNotMet` decides:
`ApproveRecord` ends the process approved, `RejectRecord` ends it rejected,
`GotoNextStep` tries *i+1* (past the last step: rejected). Otherwise its
approvers become work items:

- `user`: the named active user (by username);
- `relatedUserField`: the user a user lookup on the record names;
- `adhoc`: `nextApproverIds` of the request (one user); none given:
  `REQUIRED_FIELD_MISSING` (assumed);
- duplicates collapse to one work item.

No approver resolvable: the request fails with `INVALID_OPERATION` (assumed)
and nothing is written.

### Approve and reject

The caller must be the work item's actor, or have Modify All Data (assumed;
delegates are G75-06). `contextId` is the work item ID.

Approve: the caller's work item becomes an Approved step. With
`FirstResponse`, the step's other work items become NoResponse steps and the
step is done; with `Unanimous` it is done when no work item is left. A done
step runs its approval actions and enters the next step; after the last, the
process ends Approved.

Reject: a Rejected step; the step's other work items become NoResponse. The
step's rejection actions run, then: on the first step, or with
`RejectRequest`, the process ends Rejected; with `BackToPrevious`, the
previous step is entered again (its entry criteria are not judged again,
assumed).

Ending: Approved runs the final approval actions and keeps the lock when
`finalApprovalRecordLock`; Rejected runs the final rejection actions and keeps
the lock when `finalRejectionRecordLock`. `CompletedDate` and `LastActorId`
are set.

### Recall and reassign

`Removed` with a work item ID: allowed to users with Modify All Data or
Modify All on the object, and to the submitter when `allowRecall`. All work
items go; a Removed step is written; the recall actions run; the record is
unlocked; the instance is Removed.

Reassign: an update of `ProcessInstanceWorkitem.ActorId` to an active user,
by an admin or the current actor (assumed). The old actor gets a Reassigned
step; `OriginalActorId` keeps the first actor.

### The REST resource

`GET process/approvals` lists the active processes by object (`id`, `name`,
`description`, `object`, `sortOrder`). `POST` takes `{"requests":[...]}` and
answers with one result per request (`actorIds`, `entityId`, `errors`,
`instanceId`, `instanceStatus`, `newWorkitemIds`, `success`). Each request
runs in its own savepoint: a failed one rolls back alone. Errors are
`{statusCode, message, fields}` as in sObject Collections.

### Actions

Approval actions name the object's workflow actions (Plan 73). Field updates
and tasks run as a timed workflow action runs (`RunWorkflowItem`): a system
save of the record with the updates, then the tasks, then the workflow rules
the updates fire. The lock does not stop them (system mode, D75-07).

## Locks

A record is locked while an instance on it has `locked` set: from submit until
the end, and after the end when the matching `*RecordLock` is true. On a
locked record, an update or delete in user mode fails with `ENTITY_IS_LOCKED`
(assumed status 400) unless the caller has Modify All Data or Modify All on
the object, or the process allows `AdminOrCurrentApprover` and the caller has
a pending work item on it. System-mode automation (flows run in system
context, workflow, approval actions, roll-ups) is not stopped (D75-07). The
check sits in the save and delete pipelines (`initializeWrite`,
`initializeDelete`), so REST, Composite, Collections, Bulk, the app and loads
all meet it.

## Access

- `ProcessDefinition`: read by every API user.
- `ProcessInstance`, its steps, work items and history: read when the caller
  can read the target record (`soql` sharing clause through
  `TargetObjectId`), and object Read on the target. Admins read all.
- No create, update or delete through the API, except the work item update
  above.

## Dry run, load and extract

The dry run reports deployable `ApprovalProcess` files as supported, with the
warnings above (codes `approval-approver-unsupported`,
`approval-action-not-run`). Approval history (`ProcessInstance*`) is not
extracted or loaded (G75-08): the load report says so (`object-history-only`
is not added; the objects are skipped like other system-written history).

## App

- Record page: **Submit for Approval** when an active process exists for the
  object and nothing is pending; **Approve** and **Reject** (with a comment)
  for the current approver; **Recall** for the submitter or an admin. All go
  through the REST resource.
- An **Approval History** panel on the record page lists the steps and
  pending items, newest first.
- Home: **Items to Approve**, the caller's pending work items.

Modals follow `docs/ui-ux.md`.

## Testing

- `internal/approval`: parsing and checks from XML fixtures.
- `internal/records`: submit/approve/reject/recall/reassign paths, unanimous
  and first-response, BackToPrevious, skipped steps, actions, locks on every
  write path (update, delete, Composite, Collections, Bulk, load).
- `internal/platform`: the REST resource end to end, SOQL reads and sharing,
  `TestAccessMatrixNoUnexpectedGrants`.
- `internal/metadeploy`: deploy, retrieve, destructive, warnings.
- `internal/migration`: the new tables and catalog rows.
- Web: state tests for the buttons and panels.
