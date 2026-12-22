# Plan 74 — Process Builder

The [design](../superpowers/specs/2026-12-19-plan-74-process-builder-design.md)
says what the runtime does. This record holds what it is based on: the survey
of public process files, the observations made on the reference trial org on
2026-12-19, and the decisions, gaps and open questions that follow. The probes
are in [`compat/fixtures/plan-74/`](../../compat/fixtures/plan-74/): `scripts/`
builds and deploys synthetic processes and makes the calls, `results/` holds
the requests and responses.

## Sources

- **S1:** *Triggers and Order of Execution* (the
  [Plan 65 record](plan-65-order-of-execution.md)): processes run after workflow
  and escalation rules and before after-save flows.
- **F1:** 389 distinct public `Workflow` files, read for their shape only.
  Neither the files nor their names are in this repository.
- **O:** the reference trial org (API 67.0), as a System Administrator.

## Survey

| | Files |
|---|---|
| `Workflow` files | 389 |
| only record changes, launched flows and simple email | 279 |
| — of these, reading a field of a related record | 92 |
| — of these, reading an org-wide value (`$User`, `$Label`, …) | 12 |
| — of these, with neither | 182 |
| blocked only by an email alert | 40 |
| with scheduled actions | 103 |
| with the repeat option | 31 |

Of the 103 files with waits, all waits have a surveyed shape: no wait has a
default path, 58 belong to `onAllChanges` processes and all of those sit behind
a decision on the prior record, and no offset is fractional. The repeat
variable is named only in the root metadata; no element uses it.

The table describes 389 distinct files by what they use. A second count
measures the finished compiler: it was run over the same survey, grouped
differently into 431 distinct files, and **280 of the 431 compile**. The files
were compiled without an org's objects and fields, so a custom field that is
missing in a target org can still keep a process inactive there. Of the 151 refusals, the first diagnostic was
`unsupported-option` for 139, `invalid-reference` for 9 and `unparseable` for 3.
Unsupported actions include email alerts, Apex, Chatter, custom notifications
and approvals (G74-06). The two totals come from different groupings, so don't
compare their rows.

## Observations

| # | Observation |
|---|---|
| O1 | A process updates its own record by adding 1. Without the repeat option it runs once per save; with it, 6 times (1 + 5). Each repeat sees the new values. |
| O2 | Process A updates the record so that it meets process B. B runs again only with the repeat option. The evaluation that didn't match wasn't counted: B still ran 6 times. |
| O3 | An after-save flow's own update of the record makes no process run again, with or without the repeat option. |
| O4 | Later actions of one run see the record as it was when the run started. |
| O5 | `onCreateOnly` doesn't run on update. |
| O6 | A failing action fails the save: 400 `CANNOT_EXECUTE_FLOW_TRIGGER`, `fields` `[]`, Plan 69's prefix with the process label, then the row message directly. After-save flows return the element's own code instead. A failure in a launched process names the outer process. |
| O7 | Blank number `LessThan` 5: true. Blank `NotEqualTo` x: true. Blank `Contains` or `StartsWith`: false. Text compares without case. All as the runtime does today. |
| O8 | On create `myVariable_old` is null. Reading one of its fields is an unhandled fault. |
| O9 | `ISNEW()`, `ISCHANGED(...)` and `PRIORVALUE(...)` work in formulas over the process's record. |
| O10 | An update filtered by a blank parent Id changes nothing and goes on. |
| S1 | A scheduled action uses the record as stored when it runs. |
| S2 | `onAllChanges`: an edit that leaves the criteria cancels the action. Leaving and meeting them again queues it again. |
| S3 | `onCreateOnly`: leaving the criteria cancels nothing. |
| S4 | Both triggers: changing the date moves the action, later or sooner. A date moved into the past runs at once, as does one already past when queued. |
| S5 | A blank date queues nothing that runs. Setting it later does, though the rule isn't entered again. |
| S6 | Clearing the date cancels the run. A date then set again hadn't run 5 minutes after it was due. |
| S7 | An action that already ran doesn't run again when the date moves. |
| S8 | Deactivating the process leaves waiting actions, and they run. |
| S9 | Deleting the record drops its waiting actions. |
| S10 | A process with waiting actions can't be deleted; once they are gone, it can. |
| R1 | A condition reads `Account.Description`; the process then updates that account. Later actions, through a value and through a formula, see the changed text. The related record is read again for each use, unlike the process's own record (O4). |
| R2 | With a blank lookup, a related field is null: `IsNull` is true, `NotEqualTo` x is true, `ISBLANK` is true, and writing it to a field clears the field. |
| R3 | `myVariable_old.Account.Description` follows the old `AccountId`. |
| N1 | The "null" choice is stored as a condition or field value without a value element. `EqualTo` null is true for a blank number, text or lookup and false for 0 or text; `NotEqualTo` is the opposite. A field set to it is cleared. |

## Decisions

D74-01 to D74-06 are in the design. Added while building:

- **D74-01a, related records:** processes may read fields through up to five
  single-target lookups (R1 to R3). Ordinary flows still can't (G67-08). The
  reads use system access and don't count toward the governor limits (*our
  call*). Formula fields on related records use the interview clock.
- **D74-02a, formula fields of the record:** processes, after-save flows and
  scheduled runs read them as calculated when the run starts. `$Record__Prior`
  and the prior record have the value calculated over the old row. A formula
  that reads a parent uses the parent as it is now, so a change of only the
  parent isn't seen as a change of the field (*our call*).
- **D74-04a, what a launch needs:** the launched flow must be able to run, with
  every flow it calls in turn. So a process stays inactive when a subflow at any
  depth is missing, inactive or can't run, although Plan 71 lets the flow
  between them be active on its own. A deploy checks this against the versions
  that are active after its last write. If another change in the meantime broke
  a launch, the deploy fails and names the process. *Our call.*
- **D74-04b, fault paths:** a fault connector on a launch keeps a process
  inactive. A failure in a launched flow fails the save (O6), so that path
  would never run. *Our call.*
- **D74-05a, replacing a version:** a version with waiting actions can't be
  replaced with other bytes, as it can't be deleted (S10). The actions would
  otherwise run steps that the save didn't queue. *Our call.*
- **D74-05b, self-rescheduling:** queuing or re-timing the running event's
  replacement for the same record to run at once fails the interview. The
  failure passes through nested processes and fault connectors. The worker
  rolls back the actions and retries the original item.
- **D74-05c, invalid parked version:** when an edit reaches the process stage
  and the version that queued an undated action no longer compiles, mark that
  action failed with the compiler diagnostic. It then drops out of the
  version's waiting count. Dated actions reach the worker for diagnosis.
- **D74-05d, elements shared with the save:** a scheduled action may read a
  variable, a decision's outcome or the output of a launched flow only if its
  own path sets it. If the save or another event can also run the element that
  sets it, every way to the action must pass such an element again. Otherwise
  the process stays inactive, with the name in the reason. *Our call.*
- **D74-05e, deleting an object:** deleting a custom object deletes the
  scheduled actions of its records, in any state. *Our call.*

## Gaps

- **G74-01:** on create, a field of the prior record reads as null. Salesforce
  fails the save (O8).
- **G74-02:** processes of one object run by API name. Salesforce promises no
  order.
- **G74-03:** nested saves count toward the save depth of 16. Several processes
  that keep setting each other off can fail with the depth error before each
  has run 6 times.
- **G74-04:** a date that is cleared and set again runs its action. Salesforce
  hadn't run it 5 minutes after it was due (S6).
- **G74-05:** a later save in the same transaction that skips the stage doesn't
  re-time waiting actions (as G73-06).
- **G74-06:** processes started by a platform event, Apex, Chatter posts,
  approvals, custom notifications, quick actions, Quip and email alerts keep a
  process inactive, with the reason. Email alerts wait for Plan 79, approvals
  for Plan 75. Deploy, Setup and the dry run give the reasons.
- **G74-07:** scheduled actions inside an invocable process keep it inactive.
- **G74-08:** org-wide values (`$User`, `$Label`, `$Setup`, custom metadata)
  and lookups with several possible objects keep a process inactive. So does
  "is changed" on a field of a related record.
- **G74-09:** an edit that moves or parks a scheduled action can be missed
  while the worker's claim or lease renewal locks its item, or while its batch
  (up to 200 records) runs and the action later retries. Saves never wait
  for a locked process item. A cancellation skipped for this reason, including
  on delete, is recorded for the worker's next transaction. A successful
  action that only reads the edited source has the effects of running before
  the edit.

  A process batch reads the sources without locking them. A save or delete
  caused by the batch checks the source's stored modification stamp under
  the record's own write lock. If another transaction changed it since that
  read, the worker rolls back the whole batch and starts again in a fresh
  transaction, rechecking item ownership and cancellations. Up to three
  immediate reruns are allowed. On further contention, still-owned items
  return to pending, due five seconds later by the worker's clock, with their
  retry history intact. The conflict isn't an interview failure or a lease
  reclaim. Ordinary scheduled flow paths still read the source without a
  record lock and can overwrite a concurrent edit.
- **G74-10:** a formula field that reads a parent record uses the parent as it
  is now, also for the prior value (D74-02a). A change of only the parent
  isn't seen as a change of the field. An action due from such a formula date
  moves only when the process's own record is saved.
- **G74-11:** an action that has failed for good, after five retries, stays in
  the process's Scheduled work list. Later edits neither cancel nor move it.
- **G74-12:** an after-save flow that passes the whole record to a subflow can
  fetch the child definition before its entry condition rejects the record.
  An unused formula field on the object can therefore add one SQL read.
- **G74-13:** when several records in a save batch share a parent, each
  record starts a separate interview and can read that parent again. The
  related-record cache is shared only within one element of one interview
  batch.

Found while building, and not part of this plan: a before-save flow reads a
formula field of `$Record` as null
([G68-10](plan-68-before-save-flows.md#gaps)).

## Tests

Where to start reading. Database tests need `TEST_DATABASE_URL`,
`TEST_RECORDS_URL` and `TEST_IDENTITY_URL`.

| Observation | Tests (`internal/flow/run` unless named) |
|---|---|
| O1 | `TestProcessRepeats` |
| O2 | `TestProcessRepeatUncounted` |
| O3 | `TestProcessNotRepeatedByFlow` |
| O4 | `TestProcessSeesRunStart` |
| O5 | `TestProcessCreateOnly`, `TestInvalidCreateOnlyProcessAllowsUpdate` |
| O6 | `TestProcessError`, `TestLaunchErrorNamesOuterProcess` |
| O7 | `TestProcessBlankCompare` |
| O8 | `TestProcessPriorOnCreate` (SalesCompel's answer, G74-01) |
| O9 | `TestProcessChangeFormulas` |
| O10 | `TestProcessBlankParentUpdate` |
| S1 | `TestProcessItemRuns` (`internal/flow/schedule`) |
| S2 | `TestProcessCancels` |
| S3 | `TestProcessCreateOnlyKeeps` |
| S4 | `TestProcessRetimes`, `TestProcessQueues` (a date already past) |
| S5, S6 | `TestProcessBlankDate` (S6 differs, G74-04) |
| S7 | `TestProcessRanStaysDone` |
| S8 | `TestProcessDeactivatedRetimes`; `TestProcessItemRunsDeactivated` (`internal/flow/schedule`) |
| S9 | `TestProcessRecordDeleted`, `TestClaimedProcessItemRemovedBeforeRestore` (direct and cascade deletes, `internal/flow/schedule`) |
| S10 | `TestDeleteVersionWithWaitingItems` (`internal/metadeploy`) |
| R1 | `TestRelatedFieldReads`, `TestRelatedFormulaUsesInterviewTime` |
| R2 | `TestRelatedFieldBlank` |
| R3 | `TestRelatedFieldOfPrior` |
| N1 | `TestProcessNullChoice`; `TestCompileProcessNullChoice` (`internal/flow`) |

| Area | Tests |
|---|---|
| Compiling (D74-01, D74-05) | `TestCompileProcess`, `TestCompileInvocableProcess`, `TestCompileProcessRefusals`, `TestCompileWaitShapes`, `TestCompileWaitRefusals`, `TestCompileWaitNeedsPriorDecision`, `TestCompileWaitPathReads`, `TestWaitEventSharedElements`, `TestWaitEventRequiresLaunchOutputOnPath`, `TestWaitEventRequiresWriteOnReadingBranch`, `TestInvocableFormulaBindsInputInPreflight`, `TestRelatedFieldRefusals` (`internal/flow`) |
| Every write path (D74-02) | `TestProcessWritePaths` (`internal/platform`); `TestProcessSkips`, `TestProcessStageOrder`, `TestProcessListingQueries` (`internal/flow/run`) |
| Repeat limit and save depth (D74-03) | `TestProcessRunLimit`, `TestProcessLedgerRollsBack` (`internal/records`); `TestProcessesDepthLimit`, `TestProcessSaveDepthError` (`internal/flow/run`) |
| Launching flows (D74-04) | `TestLaunchRuns`, `TestLaunchInactiveFailsForAdmin` (`internal/flow/run`); `TestLaunchTargets`, `TestLaunchOnlyInProcesses`, `TestProcessLaunchRefusesFaultConnector` (`internal/flow`); `TestDeployProcessWithLaunchedFlow`, `TestDeployProcessWithRefusedLaunch`, `TestProcessLaunchUsesFinalReplacement`, `TestProcessLaunchChecksNestedSubflows`, `TestProcessLaunchRefusesSubflowThatCannotRun`, `TestDeployFailsWhenLaunchTargetChanges` (`internal/metadeploy`); `TestInvocableProcessNotOffered` (`internal/platform`) |
| Formula fields (D74-02a) | `TestOwnFormulaOnSave`, `TestOwnFormulaPrior`, `TestOwnFormulaInScheduledRuns`, `TestOwnFormulaDatesWaits` (`internal/flow/run`) |
| Queue and worker (D74-05) | `TestProcessOlderValuesDontDecide`, `TestProcessActionChangesDate`, `TestProcessWaitSelfReschedule` (`internal/flow/run`); `TestProcessItemTwoWorkers`, `TestProcessItemCrash`, `TestProcessItemRetries`, `TestProcessItemReplaced`, `TestProcessEditWhileItemLocked`, `TestProcessPassedOverEditUnseen` (`internal/flow/schedule`) |
| Retry and rollback (D74-05b) | `TestProcessEventCannotRetimeOwnReplacementToNow`, `TestProcessSelfRescheduleBypassesUpdateFaultConnector`, `TestOrdinaryPathRowFailuresRetryWithoutQueueDeletes` (`internal/flow/schedule`) |
| Concurrent source edits (G74-09) | `TestProcessEventPreservesCommittedSourceDescription`, `TestBusyProcessSourcePreservesUserEdit`, `TestProcessSourceEditCancelsWaitingAction`, `TestProcessSourceTwoUpdatesInSameTransaction`, `TestProcessSourceVersionBypassesFaultConnector`, `TestProcessSourceVersionRerunLimit`, `TestProcessSourceVersionSurvivesPartialSavepointRollback`, `TestProcessSourceVersionUserCrossRecordSaves`, `TestProcessSourceVersionCrossRecordWorkers` (`internal/flow/schedule`); `TestProcessSourceVersionRejectsChangedDelete` (`internal/records`) |
| Invalid parked version (D74-05c) | `TestParkedProcessFailsAfterActionFieldDeletion` (`internal/flow/run`) |
| Replacing a version (D74-05a) | `TestReplaceVersionWithWaitingItems` (`internal/metadeploy`) |
| Deleting an object (D74-05e) | `TestDeleteObjectDropsProcessItems` (`internal/metadeploy`) |
| Setup and dry run (D74-06) | `TestSetupProcessVersionReportsMissingLaunch`, `TestDryRunNamesMissingProcessVersion`, `TestScheduledListParkedItem`, `TestDryRunProcessFiles`, `TestDryRunProcessLaunch` (`internal/platform`); `TestDryRunProcess` (`internal/dryrun`) |

The acceptance step `process/rule`
(`compat/clients/node/src/candidate-process-steps.ts`, fixture in
`compat/fixtures/plan-74/acceptance/`) and the Playwright case "processes
journey en_US" (`web/test/processes.spec.ts`) run in CI only; this record
claims no result for them.

## Open questions

- **Q74-01:** does Salesforce eventually run an action whose date was cleared
  and set again (S6)?
