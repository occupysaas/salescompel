# Plan 87 — Delete-triggered flows: sources, decisions and gaps

Status: 2026-12-19. Sources (Task 1), decisions, gaps and evidence of
[Plan 87](../superpowers/plans/2026-12-19-plan-87-delete-triggered-flows.md).
Issue [#159](https://github.com/occupysaas/salescompel/issues/159).
Builds on [Plan 65](plan-65-order-of-execution.md) (the `before-delete-flows`
stage), [Plan 68](plan-68-before-save-flows.md) (entry conditions and trigger
order) and [Plan 69](plan-69-after-save-flows.md) (record elements through
the save pipeline).

## Summary

An active autolaunched flow whose start has `triggerType`
`RecordBeforeDelete` now activates and runs. It runs in the
`before-delete-flows` stage of every delete, with `$Record` holding the
record that is about to be deleted. Its record elements, subflows and
actions work as in an after-save flow. A failure fails the delete.

No authorized org with Flow was available for this plan (the brief's risk),
so nothing here is `observed`. Every row is one of:

- `documented`: a public page states it (paraphrased; sources below).
- `design`: SalesCompel's own choice.
- `assumed`: inferred from a neighboring behavior. A gap says what would
  settle it.

Policy: [CLEAN_ROOM.md](../../CLEAN_ROOM.md).

## Sources (read 2026-12-19)

| Ref | Page | Used for |
| --- | --- | --- |
| S1 | Metadata API Developer Guide, `Flow` (`FlowStart`) | `triggerType` `RecordBeforeDelete`: deleting a record starts an autolaunched flow before the record is deleted from the database (API 50.0 and later). `recordTriggerType` has the value `Delete` (API 50.0 and later); the same page says the field applies when `triggerType` is `RecordBeforeSave` or `DataCloudDataChange`. |
| S2 | Salesforce Help, "Flow Types" | A record-triggered before-delete flow launches when a record is deleted and runs in the background when the record is flagged for deletion. The page says it can update the record being deleted before it moves to the Recycle Bin. |
| S3 | Salesforce Help, "Before-Save Record-Triggered Flows" and "Record-Triggered Flow Considerations" | The short element list (Assignment, Decision, Get Records, Loop, Update Records on the triggering record, Custom Error, Collection Filter) is stated for before-save flows only. |
| S4 | Salesforce release notes (Winter '22), "Call Another Flow from a Record-Triggered Flow Using a Subflow Element" | Subflow elements are available in record-triggered flows that run after a record is saved or before a record is deleted. |
| S5 | Salesforce Help, known issue "Record trigger flow does not fire when merging the records for before delete events" | A before-delete flow ran on a delete in the app but not for the record a merge deletes (reported Winter '21, marked fixed in Spring '21). |
| S6 | Apex Developer Guide, "Triggers and Order of Execution" (Plan 65's S1) | Where before-delete automation sits in a delete. |

## Decisions

| ID | Topic | Decision | Basis |
| --- | --- | --- | --- |
| D87-01 | Stage | Active before-delete flows of the object run in Plan 65's `before-delete-flows` stage, after the access check and before the before-delete triggers stage. The record is still stored when they run. | documented (S1, S2: before the record is deleted); Plan 65's order |
| D87-02 | Start | Accepted: `processType` `AutoLaunchedFlow`, start `triggerType` `RecordBeforeDelete`, an `object`, entry `filters`, `filterLogic` and `filterFormula` as in Plan 68, and `triggerOrder`. `recordTriggerType` may be `Delete` or absent; any other value is refused. `doesRequireRecordChangedToMeetCriteria` true, an `IsChanged` filter and `scheduledPaths` are refused: a delete has no earlier version of the record and no later time to run at. | S1 (the two fields); design (what a delete can't mean). Whether Salesforce writes `recordTriggerType` on these flows is not observed (G87-02) |
| D87-03 | `$Record` | `$Record` holds the stored record with all its fields. It is read-only: an Assignment to `$Record` or one of its fields is refused at activation. There is no `$Record__Prior`. | the brief ("read-only"); design |
| D87-04 | Elements | The elements of an after-save flow: Assignment, Decision, Loop, Get, Create, Update and Delete Records, Subflow, the Send Email action, and resources. Record elements write through the full save pipeline in system context and are charged once per chunk (D69-04). An Update Records element on `$Record` with field values updates the record being deleted through a normal save before the delete goes on. Custom Error stays refused: Plan 86 added it for saves only (G87-06). | S4 (subflows); S2 (the record can be updated); S3 lists a short set for before-save only; assumed for the rest (G87-01) |
| D87-05 | Cascade | Records deleted with their parent (master-detail children and the other records a delete takes along) do not run their own before-delete flows. Only the record the caller deleted runs them. | assumed from Apex, where a cascade delete runs no trigger of the child (G87-03). It is also what the delete pipeline already does |
| D87-06 | Failure | An unhandled fault, a limit or a flow that can't run fails the delete with the shape Plan 69 observed for after-save flows: HTTP 400, the row's error code (or `CANNOT_EXECUTE_FLOW_TRIGGER`), and the message "We can't save this record because the “<label>” process failed. …". Everything the flows wrote is rolled back with the delete. The failure is logged with the new source `before-delete`. | assumed (G87-04): the wording was observed on saves only |
| D87-07 | Deleting itself | A before-delete flow that deletes the record it runs for gets `SELF_REFERENCE_FROM_TRIGGER`, which fails the delete unless a fault connector handles it. A flow that deletes another record, such as a parent, whose cascade takes the record with it fails the delete with the same code. | assumed from Apex's rule for a trigger that deletes its own record (G87-05) |
| D87-08 | Order and entry | Several flows on one object run in D68-02a order. Each evaluates its entry conditions against the record as it was read at the start of the stage. | Plan 68; design |
| D87-09 | Paths | Every delete that runs the stage runs the flows: REST, sObject Collections, Composite, Composite Graph, Bulk API 2.0 `delete` and `hardDelete`, SOAP, the app, and a Delete Records element of another flow. A data load runs no flows, as for saves. An undelete and a merge run none: Salesforce offers flows no undelete trigger, and SalesCompel has no merge. | tested for REST, Collections, Composite and both Bulk operations; S5 for merge |
| D87-10 | Dry run | An active before-delete flow the checker accepts is reported as supported. One it refuses is still `flow-inactive` with the reasons. | the brief |
| D87-11 | Failure log | `sc_flow.interview_failures.source` accepts `before-delete` (a migration), and Setup → Flow failures and the `candidate/flowFailures` API show it. | design |

## Gaps

| ID | Gap | Settles it |
| --- | --- | --- |
| G87-01 | Which elements Flow Builder offers in a before-delete flow was not observed. SalesCompel accepts the after-save set. A flow that uses an element Salesforce would not allow there can't come from a real org, so the risk is accepting too much, not too little. | Flow Builder on an org with Flow |
| G87-02 | Whether a retrieved before-delete flow carries `recordTriggerType` `Delete` or none. Both are accepted. | a retrieve of such a flow |
| G87-03 | Whether Salesforce runs a child's before-delete flow when its parent is deleted. | an org with a master-detail pair and a flow on the detail |
| G87-04 | The error a failed before-delete flow gives a REST delete, and whether the message says "save". | a delete that a flow fails, on an org |
| G87-05 | What Salesforce answers when a before-delete flow deletes its own record. | the same |
| G87-06 | Custom Error in a before-delete flow is refused (`runtime-missing`). Plan 86 added the element for before-save and after-save flows only ([G86-09](plan-86-flow-custom-errors.md#gaps)). | a follow-up that extends Plan 86 to deletes |
| G87-07 | The Help page says a before-delete flow can update the record being deleted. SalesCompel does that through a normal save (its save automation runs), not by changing `$Record` in place. Whether Salesforce allows assignments to `$Record` here is not observed. | Flow Builder |
| G87-09 | A before-delete flow that moves the record to another master of a roll-up summary (an Update Records on `$Record` that changes the master lookup) fails the delete with `UNABLE_TO_LOCK_ROW`: the delete fixes the masters it locks before the flows run. The same holds for a flow that adds a cascade child, or moves one to another master: a retry makes the same change and fails again. | take the roll-up locks after the stage, if a real flow needs it |
| G87-10 | `ISNEW`, `ISCHANGED` and `PRIORVALUE` in a formula, and reads of `$Record__Prior`, are refused because the earlier version does not exist; the reason names the missing reference, not the function. | a clearer message |
| G87-08 | The record is read once for all flows of the stage. A later flow does not see an earlier flow's update of the record in `$Record`. | none planned (same as G69-08 for after-save) |

## Evidence

- `internal/flow`: `TestBeforeDeleteStartParsed`, `TestBeforeDeleteRefusals`.
- `internal/dryrun`: `TestDryRunDeleteFlows`.
- `internal/platform`: `TestBeforeDeleteRest`, `TestBeforeDeleteEntryAndOrder`,
  `TestBeforeDeleteFaultBlocks`, `TestBeforeDeleteSelfDelete` (also short and
  malformed IDs), `TestBeforeDeleteFromFlowAndSelfUpdate`,
  `TestBeforeDeleteOtherPaths` (Collections, Composite, Bulk `delete` and
  `hardDelete`), `TestBeforeDeleteCascadeRunsParentOnly`.
