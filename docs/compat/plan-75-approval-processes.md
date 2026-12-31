# Plan 75 — Approval processes: sources and decisions

Status: 2026-12-20, implemented on branch `plan-75-approval-processes`; this
record is ready for review. The design is
[the Plan 75 spec](../superpowers/specs/2026-12-20-plan-75-approval-processes-design.md)
and the steps are in
[the Plan 75 plan](../superpowers/plans/2026-12-20-plan-75-approval-processes.md).
Builds on [Plan 73](plan-73-workflow-rules.md) (workflow actions, which
approval steps reuse) and [Plan 66](plan-66-flow-storage-activation.md)
(never active without running).

Policy: [CLEAN_ROOM.md](../../CLEAN_ROOM.md). The maintainer has authorized
no Salesforce org for this plan, so nothing here is observed. Behavior comes
from public documentation, read in a browser (page text only) on 2026-12-20.
No CLI, plugin or library source was read.

- `documented`: stated by the public source named.
- `assumed`: a SalesCompel choice. Its reason is given; each is open to an observation.

## Sources

| Ref | Source (read 2026-12-20) | What it says, in our words | Mark |
|---|---|---|---|
| S1 | Metadata API Developer Guide, [`ApprovalProcess`](https://developer.salesforce.com/docs/platform/api-metadata/references/meta-types/metadata-approvalprocess.html) | One file per process, `Object.Name.approvalProcess` in `approvalProcesses/`. `active`, `label` and `recordEditability` (`AdminOnly` or `AdminOrCurrentApprover`) are required. Allowed submitters have a type (owner, creator, user, role, role and subordinates, group, all internal users, portal and partner kinds). Entry criteria are criteria items with an optional filter logic, or a formula; `valueField` isn't allowed. Steps (at most 30) have a unique name, approvers (at most 25: user, chosen by the submitter, a user lookup field, the hierarchy field or a queue), `Unanimous` or `FirstResponse`, optional entry criteria with `ifCriteriaNotMet` (`RejectRecord` only on the first step), a reject behavior (`RejectRequest` or `BackToPrevious`, not on the first step) and their own actions. Initial, final approval, final rejection and recall actions name workflow actions. A final record lock applies on approval and on rejection. Once activated, steps can't be added, removed or reordered. | documented |
| S2 | REST API Developer Guide, Process Approvals ([GET](https://developer.salesforce.com/docs/platform/api-rest/guide/resources-process-approvals-get.html), [POST](https://developer.salesforce.com/docs/platform/api-rest/guide/resources-process-approvals-post.html), and the submit and approve examples) | `process/approvals` lists the processes by object (`description`, `id`, `name`, `object`, `sortOrder`) and takes `{"requests":[...]}` with `actionType`, `contextId`, `contextActorId`, `comments`, `nextApproverIds`, `processDefinitionNameOrId` and `skipEntryCriteria`. Each result has `actorIds`, `entityId`, `errors`, `instanceId`, `instanceStatus`, `newWorkitemIds` and `success`; a failed request doesn't undo the others. | documented |
| S3 | SOAP API Developer Guide, [`process()`](https://developer.salesforce.com/docs/platform/api/guide/sforce-api-calls-process.html) | Adds `Removed` (recall), which only admins, or the submitter when the process allows recall, may do. Faults include `ALREADY_IN_PROCESS` and `NO_APPLICABLE_PROCESS`. A named process is needed to skip entry criteria. | documented |
| S4 | Object Reference: [`ProcessDefinition`](https://developer.salesforce.com/docs/platform/object-reference/references/standard-objects/object-processdefinition.html), [`ProcessInstance`](https://developer.salesforce.com/docs/platform/object-reference/references/standard-objects/object-processinstance.html), [`ProcessInstanceStep`](https://developer.salesforce.com/docs/platform/object-reference/references/standard-objects/object-processinstancestep.html), [`ProcessInstanceWorkitem`](https://developer.salesforce.com/docs/platform/object-reference/references/standard-objects/object-processinstanceworkitem.html), [`ProcessInstanceHistory`](https://developer.salesforce.com/docs/platform/object-reference/references/standard-objects/object-processinstancehistory.html), [`ProcessInstanceNode`](https://developer.salesforce.com/docs/platform/object-reference/references/standard-objects/object-processinstancenode.html) | The fields and status values of each object; the `Steps`, `Workitems` and `StepsAndWorkitems` children of a request; work items can be updated (reassigned) and deleted; history is read through `StepsAndWorkitems`; examples use the prefixes `04a`, `04g` and `04i`. | documented |

## Decisions

| ID | Decision | Mark | Source or reason |
|---|---|---|---|
| D75-01 | A deployed process is stored as its file, parsed into `sc_setup.approval_processes`, and runs from the parsed form. Retrieve returns the stored bytes. | assumed | Plan 66 and Plan 73 pattern |
| D75-02 | A file is refused when S1 marks it invalid (missing required fields, step limits, reject and skip rules, unknown types, a formula together with criteria items) or names a workflow action the object lacks. | documented; messages assumed | S1 |
| D75-03 | Deploy validates approval processes after the objects and workflow files of the same deploy, so a process may name actions deployed with it. | assumed | Deploys aren't ordered by the file names |
| D75-04 | Once a process has been active, a deploy that changes its steps' names, order, reject behavior or skip behavior is refused. | documented | S1 |
| D75-05 | A part SalesCompel can't run is stored and reported: email alerts and outbound messages don't run (`approval-action-not-run`; [Plan 98](plan-98-outbound-messages.md) sends outbound messages from rules and flows only, G98-01); queue and hierarchy approvers aren't assigned (`approval-approver-unsupported`); portal and partner submitters match nobody (`approval-submitter-unsupported`). A unanimous step with any unsupported approver, a FirstResponse step with no supported approver, criteria it can't evaluate, or users, roles or groups the org lacks (`approval-users-missing`) keep the process inactive. | assumed | Plan 66: never active without running |
| D75-06 | `ProcessDefinition` and the four request objects are read-only setup objects backed by views; history is computed from steps and pending work items. | assumed | S4 |
| D75-07 | Approval actions (field updates and tasks) run through the workflow engine in system mode; the approval lock doesn't stop them. | assumed | The lock is for users |
| D75-08 | Entry criteria and step criteria use the workflow criteria engine. A criteria field removed after activation, or a formula that no longer compiles or evaluates, fails the submission or answer with `FIELD_INTEGRITY_EXCEPTION` instead of not matching (D75-16). | assumed | The same criteria items; a criterion that can't be judged can't authorize approval |
| D75-09 | A step whose criteria aren't met follows `ifCriteriaNotMet`: approve (skip to the next step), reject, or go to the next step. Past the last step the request is approved. | documented | S1 |
| D75-10 | `Unanimous` waits for every approver; `FirstResponse` takes the first answer and closes the others as `NoResponse`. A rejection with `BackToPrevious` returns the request to the previous step's approvers. | documented | S1, S4 |
| D75-11 | A record in approval is locked: updates and deletes (including through Composite, Collections, Bulk and delete cascades) fail with `400 ENTITY_IS_LOCKED`, except for admins, users with Modify All on the object, and for the current approver when `recordEditability` is `AdminOrCurrentApprover`. | documented; status and wording assumed | S1 |
| D75-12 | A work item is reassigned by updating its `ActorId`; an admin or the current approver may do it, and a `Reassigned` step is recorded. | documented; who may do it assumed | S4 |
| D75-13 | Request objects are readable by API users who can read the target record; `ProcessDefinition` by every API user. | assumed | History follows its record |
| D75-14 | Conversion applies the usual update lock to the Lead and explicitly supplied existing Account and Contact, even when conversion only links to them. | assumed | Keep conversion behavior consistent whether or not it overwrites Contact.LeadSource. |
| D75-15 | A successful submission replaces earlier final locks. Submission and answers require object and record Read. Assignment and reassignment require the new actor to have both. Failure rolls back the request operation. | assumed | Avoid orphaned work items without granting access. |
| D75-16 | Criteria formula errors abort submission or advancement. BackToPrevious skips steps without an approval. | assumed | A failed evaluation cannot authorize approval. A skipped step has no previous actors. |
| D75-17 | Destructive deploy refuses to remove a field update referenced by a stored process, including by deleting its whole workflow. | assumed | Preserve action references for active and inactive processes. |
| D75-18 | Record deletion removes approval history and pending work items, including for cascaded records. Undelete does not restore this history. | assumed | Avoid pending requests for missing targets. |
| D75-19 | Submit the Account ID. Submitting its person Contact returns FIELD_INTEGRITY_EXCEPTION. History follows Account sharing and D75-18. | assumed | The Account owns the pair (D78-06). |
| D75-20 | Person account edits, transfers and lead conversion follow D75-11, including the admin, Modify All and current approver exemptions. | assumed | The Account lock exempts system saves, including workflow re-evaluation (D75-19). |
| D75-21 | RecordTypeId equals and notEqual follow D73-09. They match trimmed, comma-separated 15- or 18-character IDs, developer names and labels case-insensitively. Person criteria and mirrored user lookups use the enabled catalog. An unavailable PersonEmail criterion leaves the process inactive with approval-criteria-unsupported until redeployed. | assumed | Enablement does not change deployed process state. |
| D75-22 | Permitted Account writes, including approval actions and subsequent workflow updates, mirror person fields to the Contact and regenerate Name. Setting a populated person field on a business account fails with INVALID_FIELD_FOR_INSERT_UPDATE and rolls back the request, preserving any pending work item. | assumed | Same write rules as D78-04. |
| D75-23 | Reject comments longer than 4,000 Unicode characters with STRING_TOO_LONG on `comments`. | documented limit, error and counting assumed | S4, ProcessInstanceStep.Comments (textarea(4000)). |

## Gaps

| ID | Gap |
|---|---|
| G75-01 | No org was observed: error codes and messages other than those S3 names, and the exact field values, are assumptions. |
| G75-02 | The step prefix `04h` is assumed (no example shows it). `ProcessInstanceHistory` has no prefix. |
| G75-03 | `ProcessInstanceNode` and `ProcessNode` are not modelled. |
| G75-04 | `ProcessInstanceHistory` can be queried on its own in SalesCompel; S4 documents it only as the `StepsAndWorkitems` subquery. The app uses the subquery. |
| G75-05 | Portal and partner submitters match nobody (SalesCompel has no portal users). |
| G75-06 | Delegated approvers, email approval responses, approval email templates and approval page fields are stored but not used. |
| G75-07 | Submitting for someone else (`contextActorId`) needs Modify All Data (assumed). |
| G75-08 | Approval requests and history are not extracted or loaded; processes move as metadata. |
| G75-09 | The submitter can't name themselves as the approver they choose (`nextApproverIds`). This is a deliberate safeguard, not observed behavior. |
| G75-10 | Deleting an approval process that has requests is refused (assumed). |
| G75-11 | OpportunityLineItem changes can affect Amount on a locked Opportunity. [Salesforce Help](https://help.salesforce.com/s/articleView?id=000335960&language=en_US&type=1) explains the calculation but does not address approval locks for these changes (2026-12-21). |
| G75-12 | The app's approver and reassign pickers list all active users, without search. The approver picker excludes the current user. |
| G75-13 | Undelete restores a person account and its Contact without requests or history because deletion removes the approval rows (D75-18). |
| G75-14 | A delete locks the pending requests of its cascade from an unlocked preview, before the masters. A request submitted on the root or a child between the initial pending-request EXISTS check and the root lock is deleted after the masters, so an answer to it in that window can deadlock with the delete; PostgreSQL then fails one of them. |
