# Delta: flows

Literal values come from the
[D69 record](../../../../../docs/compat/plan-69-after-save-flows.md).

## ADDED Requirements

### Requirement: After-save activation
<!-- id: flow-25 -->
Activation SHALL accept an AutoLaunchedFlow whose start has `triggerType`
RecordAfterSave, with Plan 68's start rules and the elements D69-01a lists,
and SHALL refuse an assignment to `$Record__Prior`, a scheduled path
(`unsupported-option`, naming Plan 70), and the elements Plan 67 refuses.
RecordBeforeDelete SHALL stay refused with `runtime-missing`.

#### Scenario: start parsed
- **WHEN** an after-save flow with each `recordTriggerType`, filters, a formula, the change flag and a trigger order is compiled
- **THEN** its trigger holds each of them and is marked after-save (TestAfterSaveStartParsed)

#### Scenario: refusals
- **WHEN** an after-save flow has a scheduled path, assigns `$Record__Prior.Name`, or uses a screen or a subflow
- **THEN** activation is refused naming the element (TestAfterSaveRefusals)

#### Scenario: record elements
- **WHEN** an after-save flow uses Create Records, Update Records with a filter, Update Records on `$Record` with and without fields, Delete Records, Get Records and an assignment to `$Record.Description`
- **THEN** the flow compiles (TestAfterSaveRecordElements)

#### Scenario: before-delete still refused
- **WHEN** a RecordBeforeDelete flow is activated
- **THEN** it is refused with `runtime-missing` (TestBeforeDeleteStillRefused)

### Requirement: After-save flows run after the save
<!-- id: flow-26 -->
Each active after-save flow of an object SHALL run once per created or
updated record whose entry conditions match, in Plan 65's after-save-flows
stage, in D68-02a order, in system context, with `$Record` the stored record
and `$Record__Prior` the record before the update (null on create). Its
record elements SHALL write through the full save pipeline.

#### Scenario: create and update
- **WHEN** a record is created and then updated
- **THEN** the flow runs on each (TestAfterSaveRunsOnCreateAndUpdate)

#### Scenario: stored record
- **WHEN** an after-save flow reads `$Record`
- **THEN** it sees the Id, CreatedDate and a before-save flow's change (TestAfterSaveSeesStoredRecord)

#### Scenario: order and entry conditions
- **WHEN** two flows with trigger orders and conditions match
- **THEN** they run in order, only when their conditions match (TestAfterSaveOrder, TestAfterSaveEntryConditions)

#### Scenario: no flows, no cost
- **WHEN** an object has no active after-save flow
- **THEN** a save charges nothing for the stage (TestAfterSaveNoFlowsNoCost)

### Requirement: Recursive saves
<!-- id: flow-27 -->
On a record's second or later save in one transaction, the save SHALL skip
before-save flows and every stage from assignment rules through roll-ups,
and SHALL still run validation, before and after triggers and the save. The
count SHALL reset with the unit's limits and stay across shared-limit
subrequests.

#### Scenario: self update
- **WHEN** an after-save flow updates its own record through Update Records on `$Record`
- **THEN** the change is stored, validation runs on it, and no record-triggered flow runs again (TestSelfUpdateRunsOnce, TestRecursiveSaveSkipsLaterStages)

#### Scenario: mutual flows
- **WHEN** two objects' after-save flows update each other's records
- **THEN** the chain stops without a depth error (TestMutualFlowsTerminate)

#### Scenario: count scope
- **WHEN** a Bulk unit saves two chunks, or Composite subrequests share limits
- **THEN** the count resets per chunk and is kept across the subrequests (TestEntriesResetPerBulkChunk, TestEntriesKeptAcrossSharedSubrequests)

### Requirement: After-save counting and faults
<!-- id: flow-28 -->
Each Create, Update, Delete and Get Records element SHALL be charged one DML
statement or query per chunk, depth, flow version and element; rows SHALL
count for every record. An unhandled fault SHALL fail the triggering record
with the D69-05a shape and roll back what its flows wrote.

#### Scenario: charged once
- **WHEN** a 200-row Collections create runs a flow that creates one Task each
- **THEN** all succeed, 200 Tasks exist, and the DML statement count rises by one for the element (TestAfterSaveCreateChargedOnce, TestSaveBatchOnceChargesOnce)

#### Scenario: unhandled fault
- **WHEN** a flow's Create Records fails without a fault connector
- **THEN** the save fails with the element's code and the D69-05a message, and nothing the flow wrote remains (TestUnhandledFaultRollsBack)

#### Scenario: partial success
- **WHEN** one row's flow faults in a Collections create with `allOrNone` false
- **THEN** that row fails and each other row's related record exists once (TestPartialSuccessNoDuplicateRelated)

### Requirement: Dry run flow report
<!-- id: flow-29 -->
The dry run SHALL report `flow-inactive` only for active flows the checker
refuses, with the checker's reasons.

#### Scenario: accepted flows
- **WHEN** a metadata set has an active before-save and an active after-save flow
- **THEN** neither gets `flow-inactive` (TestDryRunAcceptedFlowsNotInactive)

#### Scenario: refused flows
- **WHEN** it has an active screen flow and an active before-delete flow
- **THEN** each gets `flow-inactive` with a reason (TestDryRunRefusedFlowStillInactive)
