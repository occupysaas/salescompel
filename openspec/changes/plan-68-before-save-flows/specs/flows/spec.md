# Delta: flows

Literal values come from the
[D68 record](../../../../../docs/compat/plan-68-before-save-flows.md).

## ADDED Requirements

### Requirement: Before-save activation
<!-- id: flow-20 -->
Activation SHALL accept an AutoLaunchedFlow whose start has `triggerType`
RecordBeforeSave, an object the catalog knows and a `recordTriggerType` of
Create, Update or CreateAndUpdate, and SHALL refuse, with one reason each,
the elements and options D68-01a and D68-01b list.

#### Scenario: start parsed
- **WHEN** a before-save flow with filters, custom logic, a formula, the change flag and a trigger order is compiled
- **THEN** its trigger holds each of them (TestBeforeSaveStartParsed)

#### Scenario: refused elements
- **WHEN** a before-save flow uses Create Records, Delete Records, another Update Records, an action, a subflow, a screen, a scheduled path, or assigns `$Record__Prior` or a field the record can't take
- **THEN** activation is refused naming the element (TestBeforeSaveRefusals)

#### Scenario: record resources
- **WHEN** a formula and a decision read `$Record.Name`
- **THEN** the flow compiles (TestBeforeSaveRecordResources)

#### Scenario: after-save still refused
- **WHEN** a RecordAfterSave flow is activated
- **THEN** it is refused with `runtime-missing` (TestAfterSaveStillRefused)

### Requirement: Prior values
<!-- id: flow-21 -->
In a record-triggered flow, `IsChanged` and `ISCHANGED` SHALL compare
`$Record` with `$Record__Prior` and be false on create; `PRIORVALUE` and
`ISNEW` SHALL read the prior record. Outside one they stay refused.

#### Scenario: operator
- **WHEN** a condition uses `IsChanged` on create and update
- **THEN** it is false on create and true only when the value changed (TestIsChangedOperator)

#### Scenario: formulas
- **WHEN** a triggered flow's formula uses `ISCHANGED`, `PRIORVALUE` or `ISNEW`
- **THEN** it reads the prior record (TestPriorFormulasInFlow); in another flow it is refused (TestPriorFormulasRefusedOutsideTrigger)

### Requirement: Running before-save flows
<!-- id: flow-22 -->
On create and update, the before-save-flows stage SHALL run the object's
active before-save flows whose trigger and entry conditions match, in the
D68-02a order, each seeing the changes of the ones before, and SHALL write
their `$Record` changes with the save as automation-supplied values. They
SHALL also run, and their changes be stored, on a roll-up master save. No
flow SHALL run on a data load.

#### Scenario: create and update
- **WHEN** Create-only, Update-only and both flows exist
- **THEN** each runs on its operations (TestBeforeSaveRunsOnCreateAndUpdate)

#### Scenario: entry conditions
- **WHEN** a flow has and, or, custom logic or formula conditions, with or without the change flag
- **THEN** it runs as D68-03a says (TestEntryConditions, TestRequireChangeToMeet)

#### Scenario: order and visibility
- **WHEN** several flows run on one record
- **THEN** they run in order and each sees the earlier ones' values (TestFlowOrder, TestFlowsSeeEarlierChanges)

#### Scenario: master saves
- **WHEN** a roll-up changes a master with an active flow
- **THEN** the flow runs with the new total and its changes are stored (TestMasterSaveRunsBeforeSaveFlow)

#### Scenario: no flow on loads
- **WHEN** a data load writes
- **THEN** no flow runs (TestDataLoadRunsNoFlow)

#### Scenario: faults
- **WHEN** a flow faults, or no longer compiles
- **THEN** the save fails with D68-07a's error (TestRunRecordFault, TestDeletedFieldFailsSave)

### Requirement: Counting
<!-- id: flow-23 -->
A Get Records in a before-save flow SHALL be charged one query per chunk,
save depth, flow version and element, its rows counted every time; an object
without flows SHALL cost nothing.

#### Scenario: charge once
- **WHEN** the same element runs for many records of one chunk
- **THEN** one query is charged (TestQueryGroupOnceChargesOnce, TestRunRecordLookupChargedOnce, TestBulkLookupChargedOnce)

#### Scenario: no flows
- **WHEN** an object has no before-save flow
- **THEN** a save adds no query (TestNoFlowsNoCost)

### Requirement: Write paths
<!-- id: flow-24 -->
Before-save flows SHALL run on REST, Collections, Composite and Bulk writes,
and derived values SHALL follow their changes.

#### Scenario: each path
- **WHEN** a record is written through each path
- **THEN** the flow's values are stored (TestBeforeSaveRest, TestBeforeSaveCollections, TestBeforeSaveComposite, TestBeforeSaveBulk, TestBeforeSaveDerivedValuesFollow, TestBeforeSaveHiddenField)
