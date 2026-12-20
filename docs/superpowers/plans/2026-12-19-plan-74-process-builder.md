# Plan 74 — Process Builder: implementation plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Active Process Builder processes fire on every save path, with their record changes, launched flows and scheduled actions, and one that can't run says why.

**Architecture:**
- **`internal/flow`** rewrites a process file into the vocabulary of a record-triggered flow, then compiles it as usual. Waits become scheduled paths.
- **`internal/flow/run`** runs processes in the reserved `processes` stage and launches flows through the subflow machinery.
- **`internal/records`** knows only that a save was made by a process, and keeps a per-record ledger of runs.
- **`internal/flow/schedule`** claims a new item kind, `process`, and runs it under the version that queued it.
- **`internal/metadeploy`, `internal/dryrun`, `internal/platform`, `web/`** activate, refuse and show processes.

**Tech Stack:** Go, PostgreSQL 17, pgx v5, Vue 3, the Node acceptance client. One migration, no new dependency.

**Spec:** [docs/superpowers/specs/2026-12-19-plan-74-process-builder-design.md](../specs/2026-12-19-plan-74-process-builder-design.md) ·
**Record:** `docs/compat/plan-74-process-builder.md` (Task 1) ·
**Issue:** [#122](https://github.com/occupysaas/salescompel/issues/122)

## Global Constraints

- **All or nothing (maintainer):** one element that can't run keeps the whole process inactive, with every reason.
- **Repeat limit:** 6 runs per process, record and transaction, counting only runs that reach an action or a wait. Save depth stays 16.
- **Errors:** 400 `CANNOT_EXECUTE_FLOW_TRIGGER`, `fields` `[]`, `flowPrefix(label)` followed directly by the row message. The outermost process is named.
- **Due times:** `flow.DueAt` with the org's time zone. A past time is due at once.
- **No cost without processes:** a save issues no query beyond the one flow listing it already reads.
- **Package boundaries:** `internal/records` imports neither `internal/flow` nor `internal/platform`.
- **Clean room:** every fixture is our own. Surveyed files, their names and their contents never enter the repo, a commit message or a report.
- **Migration number** is taken at merge (0039 while building).
- **Repository rules:** no source file over 500 lines; injected clocks; no test compares elapsed time to a limit; unique top-level test names across packages; no `t.Skip` in gated tests; docs/ui-ux.md for web work.
- **Local checks:** focused `go test` per task, with `-race` for the worker, `go vet ./...`, `gofmt -l .`, `scripts/check-file-size.sh`, `scripts/check-dco.sh`. Before pushing, `npm --prefix compat/clients/node run check`. The full Go suite, acceptance and Playwright run in CI only.
- Every commit is `git commit -s` with the session's attribution lines.

## Review Focus

1. **A user edits a record while the worker is about to run its action.** Expect no deadlock: the action runs first, or the edit cancels or moves it. Pinned by `TestProcessCancelWhileLeased` (Task 8).
2. **One bad row among 200 in a partial-success request.** The failed row's repeat counts and queued actions vanish with it; the others keep theirs. Pinned by `TestProcessLedgerRollsBack` (Task 4) and `TestProcessPartialSuccessQueue` (Task 7).
3. **A process saves another object, and that object's after-save flow updates the first record.** Expect no repeat: the flow made that save, not the process (O3). Pinned by `TestProcessMarkerEndsAtSave` (Task 4).
4. **Redeploying an inactive process version that still has waiting actions, with different bytes.** Expect a refusal, as for deletion; the waiting action would otherwise run other steps. Pinned by `TestReplaceVersionWithWaitingItems` (Task 9).
5. **A process and the flow it launches in one deploy, where the flow turns out not to be runnable.** Expect both stored, both inactive, and a warning on the process that names the flow. Pinned by `TestDeployProcessWithRefusedLaunch` (Task 6).

---

### Task 1: Compat record, OpenSpec change, one more observation

Done by the controller (`sf` for the org); no subagent.

**Files:**
- Create: `docs/compat/plan-74-process-builder.md` (layout of `docs/compat/plan-73-workflow-rules.md`); `openspec/changes/plan-74-process-builder/{proposal.md,design.md,tasks.md,specs/flows/spec.md}`
- Modify: `compat/fixtures/plan-74/scripts/probe.py`, `compat/fixtures/plan-74/results/`

- [ ] **Step 1:** Record O1–O10, S1–S10, decisions D74-01..06 and the design's gaps as G74-01…
- [ ] **Step 2:** Observe (for Task 10) in the trial org a condition, a field value and a formula that read a field of an Opportunity's account: a parent changed during the run, a blank `AccountId`, and the prior record's lookup. Record as R1–R3. Delete the probe processes and records, and check that none remain.
- [ ] **Step 3:** Write the OpenSpec change, one requirement per design goal, with scenarios named after the tests below.
- [ ] **Step 4:** Commit `docs(plan-74): compatibility record and OpenSpec change`.

### Task 2: Compile processes without waits

**Files:**
- Create: `internal/flow/{process.go,process_test.go}`
- Modify: `internal/flow/{compile.go,compile_trigger.go,compile_logic.go,graph.go}`, `internal/flow/run/{logic.go,interview.go}`

**Interfaces:**
- Produces:
  ```go
  // package flow
  // Trigger gains: Process bool; Repeat bool
  // ResourceKind gains: Outcome ResourceKind = "rules" // a decision's outcome, KBoolean, read-only
  func (c *compiler) normalizeProcess(doc *xmlOption) // runs after doc.index, before declareTrigger; a no-op for other process types
  ```
- `normalizeProcess` for `Workflow`:
  - It reads the root metadata before it is stripped (`index` drops `processMetadataValues`, so read them first).
  - It removes the two record variables' declarations. It rewrites their names to `$Record` and `$Record__Prior` in reference elements and in `{!…}` merge fields, whole name only. Formulas then work as in record-triggered flows (O9).
  - It turns `startElementReference` into the start connector.
  - It sets `Trigger{Process: true, AfterSave: true, Object, OnCreate: true, OnUpdate: TriggerType == "onAllChanges", Repeat: RecursiveCountVariable present}`.
- For `InvocableProcess` only the start is rewritten. It has no trigger, and its inputs stay ordinary variables.
- Reasons print the file's own variable names, not `$Record`.
- Outcomes start false. When a decision runs, all its outcomes become false, then the taken one true.

- [ ] **Step 1: Write the failing tests** in `process_test.go`, with a small Go builder for synthetic files modeled on `compat/fixtures/plan-74/scripts/pb.py`:
  - `TestCompileProcess`: `onAllChanges`, `onCreateOnly`, the repeat option, and unusual variable names each give the trigger above.
  - `TestCompileProcessStart`: accepts a `start` with only a connector; refuses one with filters, and a file with two different starts.
  - `TestCompileProcessOutcomeCondition`: `isChangedRule_2` `EqualTo` true compiles; assigning to an outcome is refused.
  - `TestCompileProcessRefusals`: a table of reason codes. Missing object, start element or record variable is `invalid-reference`. Trigger type `onUpdateOnly`, Apex and Chatter actions, and a wait are `unsupported-option`. An `emailAlert` reason contains `email templates`. A file with two problems lists both.
  - `TestCompileInvocableProcess`: no trigger; `SObject` and `SObjectId` are inputs; a lookup by `SObjectId` compiles.
- [ ] **Step 2:** `go test ./internal/flow -run 'Process' -count=1` fails.
- [ ] **Step 3:** Implement. Don't register the types in `run/register.go` yet; the tests use `flow.RegisterType` with cleanup.
- [ ] **Step 4:** Add `TestDecisionOutcomeValues` in `internal/flow/run`: a later condition sees the taken outcome true and its siblings false, also when a loop passes the decision again. `go test ./internal/flow ./internal/flow/run -count=1` passes.
- [ ] **Step 5:** Commit `flow: compile processes`.

### Task 3: Compile waits

**Files:**
- Create: `internal/flow/{process_waits.go,process_waits_test.go}`
- Modify: `internal/flow/{graph.go,process.go}`

**Interfaces:**
- Produces:
  ```go
  // package flow
  type Wait struct { Name string; Events []ScheduledPath } // Events[i].Name is the event's name
  // Trigger gains: Waits []Wait; CancelVar string // "cancelWaits" when the file has that output collection, else ""
  // Node gains: Wait *Wait // reaching it ends the interview
  func (w Wait) PathName(event string) string                           // "<wait>.<event>"
  func (g *Graph) WaitEvent(pathName string) (ScheduledPath, bool)
  ```
- An event's `Unit` is `Days` or `Hours`. `Source` is the date field's catalog name, or `""` for the rule's time. `BatchSize` is 200. `Graph` is a view of the process that starts at the event's connector, as `finishPaths` builds it.

- [ ] **Step 1: Write the failing tests:**
  - `TestCompileWaitShapes`: before and after a date; a date/time field; from the rule's time; two events; a path that ends without returning to the wait.
  - `TestCompileWaitRefusals`: a fractional offset; `Minutes`; a date field of another object or record; a field that isn't a date; a second condition; a wait in an invocable process; an element after the wait (`defaultConnector`).
  - `TestCompileWaitNeedsPriorDecision`: an `onAllChanges` process with a way from the start to the wait that passes no decision on the prior record (directly or through a formula) is refused; `onCreateOnly` isn't.
  - `TestCompileWaitPathReads`: a path may read the record, constants, formulas over them, and a variable it sets. It may not read the prior record, an outcome of a decision outside the path, or a variable that an element outside the path assigns. Cover each through a formula too.
- [ ] **Step 2:** `go test ./internal/flow -run Wait -count=1` fails.
- [ ] **Step 3:** Implement. Reuse `referencesPrior` and the reachability walk of `finishPaths`.
- [ ] **Step 4:** Those pass, and so does `go test ./internal/flow -count=1`.
- [ ] **Step 5: Measure (controller).** Compile the surveyed files in `.superpowers/plan-74/survey/data` with a throwaway program outside the repo, with `snap` nil. Record only counts per reason in the compat record. Any refusal the design doesn't name is a defect in this task.
- [ ] **Step 6:** Commit `flow: compile scheduled actions of processes`.

### Task 4: Mark saves made by a process, and count its runs

**Files:**
- Create: `internal/records/{process.go,process_test.go}`
- Modify: `internal/records/{pipeline.go,slots.go,save_context.go,chunk_retry.go,master_save.go,transaction.go,workflow_run.go}`

**Interfaces:**
- Produces:
  ```go
  // package records
  func WithProcessSaves(ctx context.Context) context.Context // saves made with ctx are made by a process
  // SlotRow gains: Repeat() bool // the record already entered, and a process made this save
  type ProcessRun struct { /* unexported */ }
  func (a *Automation) StartProcessRun(definitionID, recordID string) (run *ProcessRun, ok bool) // ok is false after 6 counted runs
  func (r *ProcessRun) Count()                                // at the first action or wait; later calls do nothing
  func (r *ProcessRun) Decide(wait string) (latest bool)      // false when a run started later already decided this wait
  ```
- The marker belongs to one save. `runStageSequence` reads it, then runs the stages with a context without it, so that automation started by that save doesn't inherit it.
- On a marked later save `StageProcesses` stays in the mask; every other stage in `recursiveSaveSkipped` is still removed.
- The ledger lives in `saveContext` beside `entries`. It must be copied and restored at every place that copies `entries` (`chunk_retry.go`, `master_save.go`, `transaction.go`, `workflow_run.go`) and cleared where `entries` is. Copy it deeply.

- [ ] **Step 1: Write the failing tests:**
  - `TestProcessSaveKeepsStage`: a marked second save runs only `processes` of the skipped stages, with `Repeat()` true. An unmarked one runs none. A marked first save runs all, with `Repeat()` false.
  - `TestProcessMarkerEndsAtSave` (Review Focus 3).
  - `TestProcessRunLimit`: the 7th counted run gets `ok` false; uncounted runs don't count; another record and another process have their own count.
  - `TestProcessRunDecides`: an outer run's `Decide` is false for a wait that an inner run decided, and true for others.
  - `TestProcessLedgerRollsBack` (Review Focus 2): for a savepoint, a chunk retry and a failed master save.
- [ ] **Step 2:** `go test ./internal/records -run 'TestProcess' -count=1` fails.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** Those pass, and so does `go test ./internal/records -run 'Recursive|Slot|Pipeline|Retry|Savepoint|Workflow' -count=1`.
- [ ] **Step 5:** Commit `records: let a process's own saves run processes again`.

### Task 5: Run processes on saves

**Files:**
- Create: `internal/flow/run/{process.go,process_error.go,process_test.go,process_repeat_test.go}`
- Modify: `internal/flow/run/{triggered_list.go,aftersave_run.go,logic.go,register.go}`, `internal/platform/after_save_flows_test.go`

**Interfaces:**
- Consumes: Tasks 2 and 4.
- Produces:
  ```go
  // package run
  // triggeredFlows gains: processes flowsByObject // active ones, ordered by lower-case API name
  func processes(ctx context.Context, a *records.Automation, row records.SlotRow) error // the StageProcesses slot for "*"
  func processError(label string, err error) error
  ```
- `activeFlows` stays one query. It also selects active `Workflow` versions; their object comes from the compiled graph. A process that no longer compiles must still be found under its object: read `ObjectType` with a new `flow.ProcessObject(content []byte) string`, and fail the save as after-save flows do.
- The stored record is read once for all processes of a save (D74-02), and later actions keep that copy (O4).
- `register.go` registers `Workflow` and `InvocableProcess`.

- [ ] **Step 1: Write the failing tests** against PostgreSQL, each named for its observation:
  - `TestProcessRepeats` (O1): `+1` on its own record gives 1 without the option and 6 with it.
  - `TestProcessRepeatUncounted` (O2); `TestProcessNotRepeatedByFlow` (O3).
  - `TestProcessSeesRunStart` (O4); `TestProcessCreateOnly` (O5); `TestProcessBlankCompare` (O7); `TestProcessChangeFormulas` (O9); `TestProcessBlankParentUpdate` (O10).
  - `TestProcessError` (O6): the exact message `We can't save this record because the “P74 Act” process failed. Give your Salesforce admin these details. ` followed by the row message.
  - `TestProcessPriorOnCreate`: the prior record and its fields read as null (the O8 gap).
  - `TestProcessStageOrder`: after workflow rules, before after-save flows; two processes run by API name.
  - `TestProcessSkips`: a data load and a master's roll-up save run no process.
  - `TestProcessListingQueries`: an object without processes issues as many queries as before.
  - `TestProcessesDepthLimit`: two repeat processes that set each other off end in an answer, with the depth error or at 6 runs each.
- [ ] **Step 2:** `go test ./internal/flow/run -run 'TestProcess' -count=1` fails.
- [ ] **Step 3:** Implement. Run the interview with `records.WithProcessSaves(ctx)`.
- [ ] **Step 4:** Those pass, and so does `go test ./internal/flow/... -count=1`.
- [ ] **Step 5:** Add `TestProcessWritePaths` in `internal/platform`: REST, Composite, Collections (200 rows) and Bulk each fire the process once per record. Run it, then commit `flow: run processes on saves`.

### Task 6: Launch flows and invocable processes

**Files:**
- Create: `internal/flow/{launch_test.go,compile_launch.go}`, `internal/flow/run/launch_test.go`, `internal/metadeploy/{flow_plan.go,flow_plan_test.go}`
- Modify: `internal/flow/{compile_calls.go,targets.go,activate.go,graph.go}`, `internal/flow/run/{subflow.go,faults.go}`, `internal/metadeploy/{flow.go,validate.go}`, `internal/dryrun/flow.go`

**Interfaces:**
- Produces:
  ```go
  // package flow
  // SubflowOp gains: Launch bool // an actionCalls element of type flow, in a process
  type Target struct { ProcessType, TriggerType, RecordTriggerType string; Active bool; Problem string } // Problem: why the active version can't run, "" when it can
  func (t Target) launchable() bool // Active, no Problem, no trigger, AutoLaunchedFlow or InvocableProcess
  // package metadeploy
  func (s *Snapshot) plannedTargets(ctx context.Context, names []string) (map[string]flow.Target, error) // as they will be after this deploy
  ```
- `actionCalls` of type `flow` compile to a `SubflowOp` only in `Workflow` and `InvocableProcess`. Ordinary flows keep today's refusal, and a `subflows` element never reaches an invocable process.
- A launch needs `launchable()`. `StoredTargets` fills `Active` and `Problem`, so activation in Setup checks the stored flows.
- A deploy decides at validation, with `plannedTargets` instead of the trust that subflows get for names in the package. When it then applies, `flow.Activate` trusts those names for launches too, because a flow later in the order may not be active yet.
- Messages name the element and the flow, and say "doesn't exist", "isn't active", "can't be launched by a process" or "can't run: …".
- `plannedTargets` takes a flow's version from the deploy's definition, else its `Active` file, else the stored active version. It compiles that version and checks its own launches too; a cycle counts as a problem. Deploy order therefore can't change the result.
- At run time a launch of an inactive flow fails for everyone, administrators included: `The flow %s has no active version.`

- [ ] **Step 1: Write the failing tests:**
  - `TestLaunchCompiles` and `TestLaunchOnlyInProcesses`; `TestLaunchTargets`: a table over missing, inactive, triggered, screen flow, unrunnable, self and valid.
  - `TestLaunchRuns`: the record as input, an id as input; changes made by the launched flow repeat the process (D74-03).
  - `TestLaunchInactiveFailsForAdmin`; `TestLaunchErrorNamesOuterProcess` (O6).
  - `TestDeployProcessWithLaunchedFlow`: one deploy, both active, with the process's name sorting first and with the flow activated by its definition file.
  - `TestDeployProcessWithRefusedLaunch` (Review Focus 5); `TestDeployLaunchCycle`.
  - `TestDryRunProcessLaunch`: the dry run agrees with the deploy for each case above.
  - `TestInvocableProcessNotOffered`: absent from the actions API and the Run flow menu.
- [ ] **Step 2:** `go test ./internal/flow/... ./internal/metadeploy ./internal/dryrun ./internal/platform -run 'Launch|Invocable' -count=1` fails.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** Those pass, and so does `go test ./internal/metadeploy ./internal/dryrun -count=1`.
- [ ] **Step 5:** Commit `flow: let processes launch flows`.

### Task 7: Queue, cancel and re-time scheduled actions

**Files:**
- Create: `internal/migration/migrations/0039_process_items.sql`, `internal/migration/process_items_test.go`, `internal/records/{process_queue.go,process_queue_test.go}`, `internal/flow/run/{process_waits.go,process_waits_test.go}`
- Modify: `internal/migration/migrate.go`, `internal/flow/run/{process.go,triggered_list.go,register.go}`

**Interfaces:**
- The migration allows kind `process` and makes `due_at` nullable, with `CHECK (due_at IS NOT NULL OR kind='process')`. A null due time is a parked item; the worker's `due_at<=$2` never claims it. It adds a partial index on `(tenant_id, version_id)` where `kind='process'`.
- Produces:
  ```go
  // package records
  // ScheduledItem: a zero DueAt with Kind "process" parks the item.
  func (a *Automation) CancelProcessWaits(ctx context.Context, definitionID, recordID string, waits []string) error
  func (a *Automation) RetimeProcessItem(ctx context.Context, itemID string, due time.Time) error // zero parks it; resets attempts
  type ProcessItem struct{ ID, DefinitionID, VersionID, PathName string }
  func (a *Automation) WaitingProcessItems(ctx context.Context, recordID string) ([]ProcessItem, error)
  func WithRunningProcess(ctx context.Context, definitionID, pathName string, recordIDs map[string]bool) context.Context
  // package run
  // triggeredFlows gains: waiting map[string]triggerFlow // by version id: any version with waiting items
  ```
- Cancel and re-time also reach items that a worker has leased but not yet locked. They select with `FOR UPDATE SKIP LOCKED` and never wait for a locked item, because the worker holds the item and then wants the record.
- `activeFlows` stays one query: it also selects `Workflow` versions that have waiting items, active or not.
- Order at the end of a run: re-time, cancel, queue. Due times come from the record read again after the run's actions. A wait is cancelled or queued only if `ProcessRun.Decide` allows it.
- Queueing the running item's own path and record for a time that isn't after now fails with `SELF_RESCHEDULING_ASYNC_PATH`'s wording for a process; for a future time it is queued.

- [ ] **Step 1: Write the failing tests:**
  - `TestProcessItemsMigration`: old rows keep their rules; a null `due_at` is refused for `path`.
  - `TestProcessQueues`: one item per event, with due times before, after and from the rule's time, over a daylight-saving change; a past date is due now.
  - `TestProcessCancels` (S2), `TestProcessCreateOnlyKeeps` (S3), `TestProcessRetimes` (S4, both triggers, later, sooner and past), `TestProcessBlankDate` (S5, S6), `TestProcessRanStaysDone` (S7), `TestProcessDeactivatedRetimes` (S8), `TestProcessRecordDeleted` (S9).
  - `TestProcessCancelsOlderVersion`: an item of version 1 is cancelled by version 2's wait of the same name, and replaced when reached again.
  - `TestProcessActionChangesDate`: the process's own action moves the date, or moves the record out of the criteria, before the wait is reached. Cover it with and without the repeat option; the newest run decides.
  - `TestProcessRetimeKeepsRetry`: an edit that leaves the date alone doesn't reset a failed item's next attempt.
  - `TestProcessPartialSuccessQueue` (Review Focus 2).
- [ ] **Step 2:** `go test ./internal/migration ./internal/records ./internal/flow/run -run 'Process' -count=1` fails on the new tests.
- [ ] **Step 3:** Implement, and register `waits`.
- [ ] **Step 4:** Those pass. `TestProcessListingQueries` still passes.
- [ ] **Step 5:** Commit `flow: queue scheduled actions of processes`.

### Task 8: Run scheduled actions

**Files:**
- Create: `internal/flow/schedule/{process.go,process_test.go}`
- Modify: `internal/flow/schedule/{worker.go,paths.go}`

**Interfaces:**
- Consumes: `Graph.WaitEvent`, `records.WithRunningProcess`, `records.WithProcessSaves`, `run.RunScheduled`.
- `pathKey` gains `version`, so items of two versions never share a batch. `claim` adds `process` to its flow kinds.
- `runProcess` loads the version by `version_id`, active or not. An unavailable user follows D70-04a, with that version's deployer as the fallback.
- A missing version or event, or one that no longer compiles, fails the item with a message. It is never dropped silently.
- A claimed item that a later save has replaced is deleted, as `dropReplacedWorkflow` does for workflow items. Generalize that function to both kinds.

- [ ] **Step 1: Write the failing tests** with an injected clock:
  - `TestProcessItemRuns` (S1): the stored record at that moment; actions and item removal commit together.
  - `TestProcessItemRunsDeactivated` (S8), and after a newer version was activated.
  - `TestProcessItemTwoWorkers`: one run. `TestProcessItemCrash`: a rollback after the actions and an expired lease still give one result.
  - `TestProcessItemRetries`: backoff and the fifth failure as for paths; the failure is logged under the process.
  - `TestProcessItemSelfRequeue`: due at once fails the item; due tomorrow is queued.
  - `TestProcessItemBatch`: 200 records, one of them failing, 199 done.
  - `TestProcessCancelWhileLeased` (Review Focus 1): an edit that cancels, and one that moves the date, between the claim and the run. Also with the item locked: both transactions finish.
- [ ] **Step 2:** `go test -race ./internal/flow/schedule -run Process -count=1` fails.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** Those pass, and so does `go test -race ./internal/flow/schedule -count=1`.
- [ ] **Step 5:** Commit `schedule: run scheduled actions of processes`.

### Task 9: Deletion, Setup and dry run

**Files:**
- Modify: `internal/flow/store.go` (341 lines; put the new check in `internal/flow/waiting.go`), `internal/metadeploy/{flow.go,flow_destructive.go}`, `internal/platform/http_flows_scheduled.go`, `internal/dryrun/{rules.go,flow.go}`, `api/candidate-openapi.yaml`, `compat/clients/node/src/candidate-openapi-flows.ts`, `web/src/setup/{Flows.vue,FlowDetail.vue,FlowScheduled.vue,flows-api.ts,flow-scheduled.ts}`, `locales/messages/{de,en_US,fr,iw,pt_BR}.json`
- Test: beside each package; `web/test/{flows,flow-scheduled}.test.ts`

**Interfaces:**
- Produces:
  ```go
  // package flow
  var ErrWaiting = errors.New("the version has scheduled actions that haven't run")
  func Waiting(ctx context.Context, tx pgx.Tx, apiName string, n int) (int, error) // pending and running items; n 0 is every version
  ```
- `DeleteVersion`, `DeleteFlow` and `PutVersion` (when the bytes differ) return `ErrWaiting`. Failed items don't block; they go with the version.
- The deploy message: `Version 2 of flow X has 3 scheduled actions that haven't run and can't be deleted.` ("replaced" for a replacement; without a version for the whole process).
- The scheduled list's `dueAt` is null for a parked item. The page shows "When the date is set".
- Type labels: `Workflow` is "Process", `InvocableProcess` is "Process (launched by another process)", with the plan's own translations. Other types stay as they are.

- [ ] **Step 1: Write the failing tests:** `TestDeleteVersionWithWaitingItems` (S10, alone and with its process; allowed once they are gone), `TestReplaceVersionWithWaitingItems` (Review Focus 4; the same bytes are fine), `TestScheduledListParkedItem`, `TestDryRunProcess` (supported; `flow-inactive` with its reasons, the email alert's included), `TestRetrieveProcessBytes`, and the web unit tests for both labels, an unknown type and a null `dueAt`.
- [ ] **Step 2:** `go test ./internal/flow ./internal/metadeploy ./internal/dryrun ./internal/platform -run 'Waiting|Parked|DryRunProcess|RetrieveProcess' -count=1` and `npm --prefix web test` fail on them.
- [ ] **Step 3:** Implement. Change the OpenAPI document and its client check together.
- [ ] **Step 4:** Those pass, and so do `npm --prefix web run build` and the catalog completeness test.
- [ ] **Step 5:** Commit `setup: show processes and protect their waiting actions`.

### Task 10: Fields of related records

The maintainer agreed to this task on 2026-12-19.

A third of the surveyed processes that could otherwise run (92 of 279) read one, such as `[Contact].Account.Name`. Nothing else depends on it.

**Files:**
- Create: `internal/flow/{related.go,related_test.go}`, `internal/flow/run/{related.go,related_test.go}`
- Modify: `internal/flow/{compile_resource.go,compile_formula.go,graph.go}`, `internal/flow/run/expr.go`, `internal/records/automation.go`

**Interfaces:**
- Produces:
  ```go
  // package flow
  type RelatedField struct { Base string; Hops []metadata.Field; Field metadata.Field } // Hops: the lookups to follow from Base
  // Graph gains: Related map[string]RelatedField // by reference
  // package records
  func (a *Automation) RelatedRecord(ctx context.Context, object, id string) (map[string]any, error) // system access, no governor count; nil when missing or deleted
  ```
- Only in `Workflow` and `InvocableProcess`, only to read, at most 5 lookups, each with one target object. Anything else keeps its refusal. Ordinary flows don't change (G67-08).
- The lookup ids come from the run's copy of the record (O4), but the related record is read again for each element that uses it, so a later action sees an earlier action's change to it (R1). One element reads each related record once per batch. The prior record's lookups follow its old ids (R3).
- A blank lookup gives null everywhere (R2).

- [ ] **Step 1: Write the failing tests:** `TestRelatedFieldCompiles` (a condition, a value, a merge field, a formula, two hops), `TestRelatedFieldRefusals` (a write, an unknown relationship, a lookup with several targets, 6 hops, an ordinary flow), `TestRelatedFieldReads` (R1: a parent changed during the run), `TestRelatedFieldBlank` (R2), `TestRelatedFieldOfPrior` (R3), `TestRelatedFieldInScheduledPath`, `TestRelatedFieldBatch` (200 rows with one parent read it once).
- [ ] **Step 2:** `go test ./internal/flow/... -run RelatedField -count=1` fails.
- [ ] **Step 3:** Implement. Declare formula paths as `declareFormulaCallRefs` does.
- [ ] **Step 4:** Those pass, and so does `go test ./internal/flow/... -count=1`. Repeat Task 3's measurement and update the counts.
- [ ] **Step 5:** Commit `flow: read related records in processes`.

### Task 11: Acceptance, browser journey, documents

**Files:**
- Create: `compat/fixtures/plan-74/acceptance/` (one process with a field update, a launched flow and a scheduled action; its flow), `compat/clients/node/src/candidate-process-steps.ts` with its test, `web/test/processes.spec.ts`
- Modify: `compat/clients/node/src/candidate-acceptance-oauth-steps.ts`, `compat/clients/node/src/candidate-metadata.ts`, `web/playwright.config.ts`, `docs/compatibility.md`, `docs/paths/README.md`, the compat record and the OpenSpec tasks

**Interfaces:**
- The step `process/rule` follows `candidate-workflow-steps.ts`: deploy, save a record, check the update and the launched flow's change, check that the action is queued, clear the criteria, check that it is gone, clean up. It never waits for the clock.
- The browser journey deploys an inactive process, activates it in Setup, sees the type "Process", saves a record on its page, and sees the changed field.

- [ ] **Step 1:** Write the step, its unit test and the journey. `npm --prefix compat/clients/node run check` passes; `npx playwright test --list` in `web/` shows the journey.
- [ ] **Step 2:** Update the documents: what runs, every gap, the survey counts, the tests per observation.
- [ ] **Step 3:** Run the local checks in Global Constraints. Commit `plan-74: acceptance and close-out`.
- [ ] **Step 4:** After the whole-branch review, push, open the pull request with `Closes #122` and the `full-ci` label, and leave acceptance and Playwright to CI.
