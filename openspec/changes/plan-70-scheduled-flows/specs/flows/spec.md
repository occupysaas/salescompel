# Delta: flows

Literal values come from the
[D70 record](../../../../../docs/compat/plan-70-scheduled-flows.md).

## ADDED Requirements

### Requirement: Scheduled path activation
<!-- id: flow-30 -->
Activation SHALL accept scheduled paths on an after-save flow as D70-01a
lists them (signed offsets in Minutes, Hours, Days, Weeks or Months from the
trigger or from a date or date/time field, a batch size of 1–200, at most
one async path, no immediate path required), compile each path into its own
graph sharing the flow's resources, and SHALL refuse what D70-01a refuses
with its code and the observed message.

#### Scenario: paths parsed
- **WHEN** an after-save flow has trigger-time and field-time paths, a negative offset, an async path and a batch size
- **THEN** its trigger holds each path with its graph starting at the path's first element (TestScheduledPathsParsed, TestScheduledPathGraphStartsAtPath)

#### Scenario: path refusals
- **WHEN** a path uses a text field, the unit Years, a batch size of 201, `$Record__Prior`, a second async path, or a trigger time on a flow that runs every time the conditions are met
- **THEN** activation is refused naming the path or element (TestScheduledPathRefusals)

### Requirement: Schedule-triggered activation
<!-- id: flow-31 -->
Activation SHALL accept an AutoLaunchedFlow whose start has `triggerType`
Scheduled with a Once, Daily or Weekly schedule, a start date and time, and
an optional object with filters, and SHALL refuse other frequencies and a
filter formula with `unsupported-option`. The dry run SHALL NOT report such
flows as `flow-inactive`.

#### Scenario: schedule parsed
- **WHEN** Once, Daily and Weekly schedules with and without an object are compiled
- **THEN** the graph holds the schedule (TestScheduleStartParsed, TestDryRunScheduledFlowsNotInactive)

#### Scenario: schedule refusals
- **WHEN** a schedule is Monthly or has a filter formula
- **THEN** activation is refused with `unsupported-option` (TestScheduleRefusals)

### Requirement: Scheduled work is queued with the save
<!-- id: flow-32 -->
When an after-save flow's immediate path runs for a record, the save SHALL
queue one item per path whose time is computable and one async item, in the
save's own transaction, recording the saving user. Every update SHALL cancel
a flow's pending items when the record no longer meets its conditions, and
re-time or re-queue field-time paths whose field changed (D70-03a). A delete
SHALL remove the record's pending items. A failed or rolled-back save,
including a partial-success attempt that is replayed, SHALL leave no item.

#### Scenario: queue in the unit
- **WHEN** a unit that queued items rolls back
- **THEN** no item remains (TestQueueScheduledInUnit)

#### Scenario: queue, cancel, re-time, delete
- **WHEN** a record is created, updated out of the conditions, updated with a new time field value, or deleted
- **THEN** its items are queued, cancelled, re-timed or removed (TestAfterSaveQueuesPaths, TestAfterSaveCancelsWhenNoLongerMatching, TestAfterSaveRetimesOnSourceChange, TestDeleteRemovesPendingItems)

#### Scenario: partial success
- **WHEN** a Collections create of three with `allOrNone` false fails on row 2
- **THEN** rows 1 and 3 have exactly one item each and row 2 none (TestScheduledItemsPartialSuccessNoDuplicates)

### Requirement: Due path items run in leased batches
<!-- id: flow-33 -->
Scheduler workers SHALL claim due path and async items tenant by tenant with
`FOR UPDATE SKIP LOCKED` and a lease, run each definition and path's items
in batches of its batch size through the flow runtime, under the
definition's active version, as the item's user, in system context. An item
whose record is gone, whose definition has no active version, or whose path
the active version lacks SHALL be deleted. A faulted interview SHALL fail
only its item, which is retried 15, 30, 60, 120 and 240 minutes later and
then stays failed; a limit SHALL fail the batch's items the same way. An
expired lease SHALL be reclaimed, and an item reclaimed too often SHALL fail.
An infrastructure error SHALL release the group's items a minute later and
count a reclaim, a panic SHALL fail them like a fault and leave the worker
running, and one tenant's claim error SHALL NOT stop the other tenants.

#### Scenario: running
- **WHEN** items are due, not due, or more than a batch
- **THEN** due items run once in batches and others wait (TestSchedulerRunsDuePathItem, TestSchedulerSkipsNotDue, TestSchedulerBatches)

#### Scenario: failures
- **WHEN** one interview faults, a batch hits a limit, or a lease expires
- **THEN** only that item fails and is retried, the batch fails, or the item is reclaimed (TestSchedulerItemFaultIsolated, TestSchedulerRetriesFailedItem, TestSchedulerLimitFailsBatch, TestSchedulerReclaimsExpiredLease)

#### Scenario: errors and panics
- **WHEN** storage fails, a step panics, a tenant's claim fails, or Run panics
- **THEN** the items back off and fail after ten reclaims, the items fail like a fault, the next tenant still runs, and the worker keeps polling (TestSchedulerReleasesLeaseAfterStorageFailure, TestSchedulerReleaseFailsAfterMaxReclaims, TestSchedulerPanickingStepFailsItem, TestScheduleRunPanicAdvances, TestSchedulerClaimErrorSkipsTenant, TestSchedulerRunRecoversPanic)

#### Scenario: two workers
- **WHEN** two workers poll the same tenant
- **THEN** each due item runs once (TestSchedulerTwoWorkersRunOnce)

#### Scenario: gone or changed
- **WHEN** an item's record was deleted, its flow deactivated, or a new version activated
- **THEN** it is deleted without a failure, or runs under the new version (TestDueItemRecordGone, TestDueItemInactiveVersion, TestDueItemRunsActiveVersion)

### Requirement: Schedule-triggered flows run on their schedule
<!-- id: flow-34 -->
Each active Scheduled version SHALL have one schedule row due at its first
occurrence after it is first seen, in the org's time zone. A due row SHALL
run one interview per matching record in batches of 200, each batch its own
unit, or one interview without an object, then store the first occurrence
after now or, for Once, be deleted. A row of an inactive version SHALL be
deleted. After downtime, a missed schedule SHALL run once and overdue path
items each once. A schedule whose deploying user is inactive SHALL record
the error and move to its next occurrence, and a failed recurring schedule
row SHALL move to its next occurrence, keeping its error.

#### Scenario: schedules
- **WHEN** a Scheduled version is activated, runs over 450 matching records, has no object, is Once, is deactivated or replaced
- **THEN** its row is created, three batches run, one interview runs, the row is deleted or re-created (TestScheduleRowCreatedOnActivation, TestScheduleRunsOverMatchingRecords, TestScheduleNoObjectRunsOnce, TestScheduleOnceDeletedAfterRun, TestScheduleRowRemovedOnDeactivate, TestScheduleNewVersionNewRow)

#### Scenario: unavailable deployer or failed row
- **WHEN** the deploying user is inactive, or the row has failed
- **THEN** the row records the error and moves to its next occurrence, or a Once row is deleted (TestScheduleInactiveDeployerAdvances, TestScheduleFailedRowAdvances)

#### Scenario: downtime
- **WHEN** the server was off for 3 days with a daily schedule and 5 overdue path items
- **THEN** the schedule runs once, each item once, and the next time is after now (TestSchedulerCatchUpAfterDowntime)

### Requirement: Time arithmetic
<!-- id: flow-35 -->
Schedules and Days, Weeks and Months offsets SHALL use the org's
`TimeZoneSidKey` wall-clock time; Minutes and Hours offsets SHALL add
elapsed time. A schedule's start time SHALL be read as org-local time.

#### Scenario: offsets and occurrences
- **WHEN** due times and next occurrences are computed, including across a daylight-saving change
- **THEN** they follow the rules above (TestDueAtOffsets, TestDueAtEmptySource, TestNextOccurrenceDaily, TestNextOccurrenceWeekly, TestNextOccurrenceOncePassed, TestNextOccurrenceDST)

### Requirement: Scheduler workers in serve
<!-- id: flow-36 -->
`serve` SHALL start `--scheduler-workers` workers (default 1, 0 none,
negative an error) on their own pool. Items SHALL be queued from REST,
Collections and Bulk saves, and not from data loads.

#### Scenario: wiring
- **WHEN** `serve` starts, or records are saved through each write path
- **THEN** workers start as configured and items are queued and run (TestSchedulerWorkersFlag, TestScheduledPathRest, TestScheduledPathCollections, TestScheduledPathBulk, TestScheduledPathDataLoadQueuesNothing)

### Requirement: Pending and failed work in the app
<!-- id: flow-37 -->
The app SHALL list a flow's pending and failed scheduled items (failed
first, then newest due first, at most 200) and SHALL let a user with Modify
All Data delete one, except a running item or a flow's schedule row.

#### Scenario: list and delete
- **WHEN** an admin opens a flow with scheduled work, deletes an item, or a user without Modify All Data asks
- **THEN** the items are listed, the item is gone, or the request is refused (TestFlowScheduledList, TestFlowScheduledDelete, TestFlowScheduledNeedsModifyAllData)
