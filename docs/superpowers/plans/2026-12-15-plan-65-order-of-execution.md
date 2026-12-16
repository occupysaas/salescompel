# Plan 65 — Order of execution: implementation plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Every record create, update, upsert, delete and undelete runs one ordered sequence of named stages with empty automation slots; a roll-up change saves the master once per chunk (its validation rules run); automation work counts against Salesforce's limits and a 16-deep save depth.

**Architecture:** `internal/records/pipeline.go` holds the stage lists and the runner. Today's `hookedWrite`, `insertRecord`, `updateRecordFrom`, `hookDelete`, the delete and undelete code become stage functions, unchanged in behavior. A per-transaction `saveContext` in `ctx` carries limit counters, depth, entry counts, the master queue and the post-commit queue. `internal/platform`, `internal/bulk` and `internal/load` open one unit per Salesforce transaction and end a chunk before each commit point. Slots are filled through `RegisterSlot`; only tests fill them in this plan.

**Tech Stack:** Go (`go.mod`), PostgreSQL 17, pgx v5, the Node acceptance client (`compat/clients/node`). No new dependency, no migration.

**Spec:** [docs/superpowers/specs/2026-12-15-plan-65-order-of-execution-design.md](../specs/2026-12-15-plan-65-order-of-execution-design.md) ·
**Record:** `docs/compat/plan-65-order-of-execution.md` (Task 1) ·
**Issue:** [#113](https://github.com/occupysaas/salescompel/issues/113)

## Global Constraints

- No source file over 500 lines (`sh scripts/check-file-size.sh`). `write.go` is 450 and `hooks.go` 215 today: code that leaves them goes to the new files named below; they only shrink.
- No test compares elapsed time to a limit; waits use deadlines of seconds (AGENTS.md, "Timing in tests").
- Limits: SOQL queries 100, query rows 50,000, DML statements 150, DML rows 10,000; save depth 16. Messages exactly `Too many SOQL queries: 101`, `Too many query rows: 50001`, `Too many DML statements: 151`, `Too many DML rows: 10001`, `maximum trigger depth exceeded`.
- Bulk API 2.0 and data load: one chunk per 200 rows. Every other path: one chunk per unit.
- Unit = one Salesforce transaction: a Composite Graph graph, a Composite Batch subrequest, otherwise the request; a Bulk or load job transaction.
- Only work done through `Automation` counts against limits and depth. The caller's own write, the record service's SQL, hooks, roll-up calculation and the master save count nothing.
- Validation rules run in both save modes. System writes keep exactly their current stages (D62-16).
- Load mode runs no slot and no master save.
- Local checks only: focused `go test` per task, `go vet ./...`, `gofmt -l .`, `sh scripts/check-file-size.sh`, `sh scripts/check-dco.sh`. No acceptance script, no Playwright, no full `go test ./...` (AGENTS.md).
- Every commit `git commit -s`, with the session's attribution lines.
- Test databases: the per-plan container `sc-p65-pg` on port 55465 (memory "Local test database"); `TEST_DATABASE_URL` as the record's operator guide says.

## Review Focus

1. **A path that skips the unit end.** A write path that commits without `EndUnit` leaves a master unsaved and its rule unchecked. Expect: the commit fails loudly. Pinned by `TestCommitRefusesUndrainedUnit` (Task 6) and the all-paths order test (Task 7).
2. **Collections `allOrNone=false` where only some rows break a master rule.** Expect: those rows fail with the rule's error, the others are saved, and the master ends at the value of the saved rows only. Pinned by `TestCollectionsPartialMasterFailureRetries` (Task 7).
3. **A Bulk job of 401 rows under one master.** Expect: three chunks, the master saved three times, counters reset at rows 201 and 401. Pinned by `TestBulkChunkBoundaries` (Task 8).
4. **A detail reparented between two masters in one request.** Expect: both masters in the queue, both saved once, in lock order. Pinned by `TestMasterQueueReparentSavesBoth` (Task 6).
5. **A slot that recurses through `Save` on its own record.** Expect: the 17th nested save fails with `maximum trigger depth exceeded` and nothing from the chain is stored. Pinned by `TestDepthLimitRollsBackChain` (Task 9).

---

### Task 1: Observation, record and OpenSpec change

**Files:**
- Create: `docs/compat/plan-65-order-of-execution.md`
- Create: `openspec/changes/plan-65-order-of-execution/{proposal.md,design.md,tasks.md,specs/records/spec.md}` (copy the layout of `openspec/changes/plan-38-opportunities/`)
- Create: `compat/fixtures/plan-65/` (the flows and rules deployed for observation, as retrieved)

**Interfaces:**
- Produces: decision ids D65-01… (one per spec decision M65-01…12, numbered in that order), gap ids G65-01…, question ids Q65-01…; the observed wire shape of a limit error (`Status`, `Code`) that Task 9 uses.

- [ ] **Step 1:** Read S1 ("Triggers and Order of Execution"), S2 ("Execution Governors and Limits"), S3 (Flow help, "Record-Triggered Flows" and re-run rules) and the Apex guide's "Bulk DML Exception Handling" in a browser. Record each statement of the spec's "The order" list as `documented` with the source, or `assumed`.
- [ ] **Step 2:** On the reference trial org (memory "Reference trial org": energy-agility, access-token `sid` login, expires 2027-01-03) run observations 1–6 of the spec's "Task 1: observation", plus: (7) Collections `allOrNone=false` with three rows where one breaks a master rule: which rows fail, does the master end at the other rows' total (partial-success retry). Use only the REST API, Metadata API and the org's UI; no CLI or library source (CLEAN_ROOM.md). Save each deployed file under `compat/fixtures/plan-65/` and each response body in the record.
- [ ] **Step 3:** Write the record: sources, the observation table, D65/G65/Q65 rows. Gaps to list at least: CPU time not counted; per-row stages (no batch triggers); limit chunk reset per 200 rows if not observed; cascade-deleted rows run no slot; lead convert and other system writes' automation (Q65 for Plans 68–69); the limit error's wire shape if not observed. Where an observation contradicts M65-01 or M65-02, write the observed rule and the stage change it implies; Tasks 3 and 6 follow the record.
- [ ] **Step 4:** Write the OpenSpec change: one requirement per spec goal, scenarios taken from the test names in Tasks 2–9.
- [ ] **Step 5:** `sh scripts/check-dco.sh`; commit `docs(plan-65): record, observation and OpenSpec change`.

### Task 2: Save context, limits and modes

**Files:**
- Create: `internal/records/save_context.go`, `internal/records/save_context_test.go`

**Interfaces:**
- Produces:
  - `type SaveMode int` with `ModeUser`, `ModeSystem`.
  - `type LimitError struct{ Message string }`; `func (e *LimitError) Error() string` returns `Message`.
  - `func BeginUnit(ctx context.Context) context.Context` adds a fresh `saveContext`; nested `BeginUnit` replaces it (a Graph graph inside a request).
  - unexported: `unit(ctx) *saveContext` (nil when none); `(*saveContext).countQuery(rows int) error`, `countDML(rows int) error`, `enter() (leave func(), err error)` (depth), `entered(id string) int` (increments and returns the per-record after-save entry count), `resetChunk()`.
  - constants `maxQueries = 100`, `maxQueryRows = 50000`, `maxDMLStatements = 150`, `maxDMLRows = 10000`, `maxSaveDepth = 16`.

- [ ] **Step 1: Write the failing tests** (no database):
  - `TestQueryLimit`: 100 `countQuery(1)` succeed; the 101st returns `*LimitError` with `Message == "Too many SOQL queries: 101"`.
  - `TestQueryRowLimit`: `countQuery(50000)` succeeds; `countQuery(1)` then fails with `"Too many query rows: 50001"`.
  - `TestDMLStatementLimit`: 150 `countDML(1)` succeed; 151st `"Too many DML statements: 151"`.
  - `TestDMLRowLimit`: `countDML(10000)` then `countDML(1)` fails `"Too many DML rows: 10001"`.
  - `TestDepthLimit`: 16 nested `enter()` succeed; the 17th fails `"maximum trigger depth exceeded"`; after every `leave()` depth is 0.
  - `TestResetChunk`: after 100 queries, `resetChunk()`, one more query succeeds; depth and entry counts survive the reset.
  - `TestEntryCount`: `entered("001A")` returns 1, 2, 3; `entered("001B")` returns 1.
  - `TestBeginUnitFresh`: counters of a new unit start at zero; the outer unit's counters are unchanged by work in an inner one.
- [ ] **Step 2:** `go test ./internal/records -run 'Limit|Depth|ResetChunk|EntryCount|BeginUnit' -count=1` fails (undefined).
- [ ] **Step 3:** Implement in `save_context.go`; the context key is an unexported struct type, as `systemWriteKey`.
- [ ] **Step 4:** Same command passes.
- [ ] **Step 5:** Commit `records: save context, limits and depth`.

### Task 3: Stage lists and runner; create and update move into it

**Files:**
- Create: `internal/records/pipeline.go` (stage names, lists, masks, runner), `internal/records/pipeline_save.go` (the create/update stage functions), `internal/records/pipeline_test.go`
- Modify: `internal/records/hooks.go` (`hookedWrite` becomes a call into the runner), `internal/records/write.go` (`create`, `update`, `insertRecord`, `updateRecordFrom` delegate; their bodies move to `pipeline_save.go`)

**Interfaces:**
- Consumes: Task 2's `unit`, `enter`.
- Produces:
  - `type Stage string`; constants, exact values: `access`, `prepare`, `before-save-flows`, `before-triggers`, `system-before`, `validate`, `duplicate-rules`, `save`, `system-after`, `after-triggers`, `assignment-rules`, `auto-response-rules`, `workflow-rules`, `escalation-rules`, `processes`, `after-save-flows`, `entitlement-rules`, `rollups`, `sharing`, `post-commit`, plus for deletes and undeletes `before-delete-flows`, `after-delete-flows`, `after-undelete-flows`.
  - `var SaveStages, DeleteStages, UndeleteStages []Stage` in the spec's orders.
  - `type stageMask map[Stage]bool`; `maskFull`, `maskWorkflowResave` (`system-before`, `validate` without rules, `save`, `system-after`, `before-triggers`, `after-triggers`), `maskMasterSave` (Task 6).
  - `type saveState struct` (per row: db, principal, object, op, id, caller values, data, extra, before row, hidden defaults, hook, mask, mode, rules on/off, the `rollupWrite`).
  - `func runStages(ctx context.Context, s *saveState, stages []Stage) error`: runs each stage in the list that the mask includes; a stage with no function is a no-op.
  - test hook `var stageObserved func(ctx context.Context, st Stage, s *saveState)` (nil in production), called once per stage that runs.
- Rule for M65-01: `system-before` (today's `Hook.Before`) runs after slots 3–4, unless the record (Task 1) says otherwise.
- Roll-up calculation stays where it is in this task (inside `save`); Task 6 moves it.

- [ ] **Step 1: Write the failing tests:**
  - `TestSaveStageOrder`: `SaveStages` equals the 20 names above in order; `DeleteStages` = `access, before-delete-flows, before-triggers, system-before, save, system-after, after-triggers, after-delete-flows, rollups, sharing, post-commit`; `UndeleteStages` = `access, save, system-after, after-triggers, after-undelete-flows, rollups, sharing`.
  - `TestRunnerHonorsMask`: with `stageObserved` recording, a create on `Account` (fixture from `validation_rules_test.go`'s `ruleFixture`) records every stage of `SaveStages`; under `maskWorkflowResave` it records exactly that mask's stages in list order.
  - `TestHookOrderUnchanged`: a test hook on a fixture object records `Before`, the rule check and `After`; their relative order equals today's (Before → rules → row written → After).
- [ ] **Step 2:** `go test ./internal/records -run 'SaveStageOrder|RunnerHonorsMask|HookOrderUnchanged' -count=1` fails.
- [ ] **Step 3:** Move the code. `hookedWrite`'s steps map to `prepare` and `system-before`; `insertRecord`/`updateRecordFrom` map to `prepare` (record type, references, currency, `Validate`, owner, lookups), `validate` (`enforceWrite`), `save` (roll-up begin and finish, stamps, precondition, auto numbers, statement, `syncSearch`); `Hook.After` to `system-after`; `touched` and ownership transfer to `sharing`. Plain-path objects (no hook) run the same list with empty hook stages. Both `insertRecord` and `updateRecordFrom` keep their signatures as thin wrappers for the system-write callers until Task 5.
- [ ] **Step 4:** The step-1 tests pass, and the existing package suite passes unchanged: `go test ./internal/records -count=1` (this package only; the full repo suite is CI's).
- [ ] **Step 5:** `gofmt -l . && go vet ./internal/records && sh scripts/check-file-size.sh`; commit `records: save stages and runner for create and update`.

### Task 4: Delete and undelete sequences

**Files:**
- Create: `internal/records/pipeline_delete.go`
- Modify: `internal/records/delete.go` (`deleteRecord`, `deleteLive`), `internal/records/undelete.go` (`eachBinID`'s restore), `internal/records/hooks.go` (`hookDelete` becomes `system-before` / `system-after`)
- Test: `internal/records/pipeline_delete_test.go`

**Interfaces:**
- Consumes: Task 3's `runStages`, `DeleteStages`, `UndeleteStages`, `stageObserved`.

- [ ] **Step 1: Failing tests:** `TestDeleteStageRun` (a delete of an `Opportunity` records `DeleteStages` in order, `BeforeDelete` inside `system-before`, `AfterDelete` inside `system-after`); `TestPrepareDeleteActionInSystemAfter` (an `EmailMessage` delete runs its `PrepareDelete` action after the row is gone); `TestUndeleteStageRun`; `TestCascadeRowsRunNoSlot` (a recording slot on the child object of a cascade sees no call; G65).
- [ ] **Step 2:** Run `go test ./internal/records -run 'DeleteStageRun|PrepareDeleteAction|UndeleteStageRun|CascadeRowsRunNoSlot' -count=1`; fails.
- [ ] **Step 3:** Move the code; the cascade keeps `cascadeDeletes`.
- [ ] **Step 4:** Step-1 tests and `go test ./internal/records -count=1` pass.
- [ ] **Step 5:** Commit `records: delete and undelete stages`.

### Task 5: Slots and system-write masks

**Files:**
- Create: `internal/records/slots.go`, `internal/records/slots_test.go`
- Modify: the system-write callers of `insertRecord` / `updateRecord` (`files_hooks.go`, `lead.go`, `lead_convert*.go`, `quote_sync.go`, `quote_mirror.go`, `setup_write*.go`, `undelete*.go`) to call the runner with a named mask.

**Interfaces:**
- Produces:
  - `type SlotRow interface { Object() string; Op() string; ID() string; New(field string) any; Old(field string) any; Set(field string, value any) error }` (`Set` only in before-save stages; elsewhere it returns an error).
  - `type SlotFunc func(ctx context.Context, a *Automation, row SlotRow) error`.
  - `func RegisterSlot(stage Stage, object string, fn SlotFunc)`: `object` `"*"` means every object; panics for a stage that is not a slot (`access`, `prepare`, `system-before`, `validate`, `save`, `system-after`, `rollups`, `sharing`).
  - `type Automation struct` (Task 9 adds its methods).
  - test hook `func resetSlotsForTest()`.
  - masks `maskSystemInsert`, `maskSystemUpdate`, `maskSetupWrite`, `maskLeadConvert`, `maskQuoteSync`, `maskFileWrite`: each exactly the stages that caller runs today (most: `prepare`, `save`, rules off).
- Load mode: every slot is skipped when `p.Load` (stage load behavior `LoadSkip`).

- [ ] **Step 1: Failing tests:** `TestRegisterSlotRefusesSystemStage`; `TestSlotRunsForObjectAndStar` (a slot on `Account` and one on `"*"` both run on an Account create, `Account`'s first, then `"*"`); `TestSlotSetOnlyBeforeSave` (`Set` in `after-save-flows` returns an error; in `before-save-flows` the value is stored); `TestSlotErrorFailsRow` (a slot error returns that error and nothing is stored); `TestLoadSkipsSlots`; `TestSystemWriteMasks` (for each named system write, `stageObserved` records exactly its mask, and no slot runs).
- [ ] **Step 2:** Run `go test ./internal/records -run 'Slot|SystemWriteMasks|LoadSkipsSlots' -count=1`; fails.
- [ ] **Step 3:** Implement; registration order within a stage: the object's slots in registration order, then `"*"` slots.
- [ ] **Step 4:** Step-1 tests and `go test ./internal/records ./internal/load -count=1` pass.
- [ ] **Step 5:** Commit `records: automation slots and system-write masks`.

### Task 6: Roll-ups stage, master queue and the master's save

**Files:**
- Create: `internal/records/master_save.go`, `internal/records/master_save_test.go`
- Modify: `internal/records/pipeline_save.go` (calculation leaves `save` for `rollups`), `internal/records/pipeline_delete.go`, `internal/records/rollup_write.go` (`finish` / `finishRollupUpdate` report the masters whose values changed), `internal/records/transaction.go` (`WithTenantTx` refuses to commit an undrained unit), `internal/records/service.go` (`Within` opens a unit and ends it)

**Interfaces:**
- Consumes: Task 2's `saveContext`, Task 3's runner.
- Produces:
  - `func (t *Tx) EndChunk(ctx context.Context) error`: drains the master queue (each master saved once, in `sortedMasters` lock order, under `maskMasterSave`), then `resetChunk()`.
  - `func (t *Tx) EndUnit(ctx context.Context) error`: `EndChunk`, then runs the post-commit queue's registration check (the queue itself runs after commit; empty in this plan).
  - `type MasterFailure struct{ Object, ID string; Err error; Rows []int }`; `EndChunk` returns `*ChunkError{Failures []MasterFailure}` when master rules fail; `Rows` are the indexes (in chunk order) of the rows that changed that master, recorded as rows enter the queue through `func MarkRow(ctx context.Context, row int)` which write paths call before each row.
  - `maskMasterSave` = `before-save-flows`, `before-triggers`, `validate` (rules on), `duplicate-rules`, `after-triggers`, `assignment-rules`, `auto-response-rules`, `workflow-rules`, `escalation-rules`, `processes`, `after-save-flows`, `entitlement-rules`, `rollups`, `sharing`.
  - `var errUndrainedUnit` (500, `UNKNOWN_EXCEPTION`).
- The queue keeps, per master, its roll-up values at first entry in the chunk; a master is saved only when its values at `EndChunk` differ (D65 from Task 1). `ISCHANGED` / `PRIORVALUE` on the master see the first-entry values.
- Master locks stay at `save` (stage 8); calculation moves to `rollups` (stage 18), after `system-after`. Load mode: `deferDerived` as today, nothing queued.

- [ ] **Step 1: Failing tests** (fixture `newRollupDB` plus `installRule` on the master):
  - `TestMasterRuleFailsDetailCreate`: master rule `Total__c > 100`; a detail create of 150 through `Tx.Create` then `EndUnit` returns `*ChunkError` whose failure is `FIELD_CUSTOM_VALIDATION_EXCEPTION` with the rule's message; the transaction stores nothing.
  - `TestMasterRuleOnUpdateDeleteUndeleteReparent`: same rule fails on each operation.
  - `TestMasterSeesFinalValue`: two details of 60 and 40 under one master with rule `Total__c > 100`; in one unit, update the first to 10 and the second to 90: `EndUnit` succeeds (the in-between total 150 is never checked).
  - `TestMasterSavedOncePerChunk`: a recording slot in `after-save-flows` on the master object sees one call for three detail writes.
  - `TestUnchangedRollupRunsNoMasterSave`: a detail update that changes no summarized field queues nothing.
  - `TestMasterPriorValue`: rule `PRIORVALUE(Total__c) = 0 && Total__c > 0` fires on the first detail of an empty master.
  - `TestMasterQueueReparentSavesBoth` (Review Focus 4).
  - `TestMasterSaveSkipsAccessAndHooks`: a user without edit access to the master saves a detail; the master's `Hook.Before` (a test hook) does not run.
  - `TestLoadModeNoMasterSave`.
  - `TestCommitRefusesUndrainedUnit` (Review Focus 1): `WithTenantTx` whose `fn` queues a master and returns without `EndUnit` returns `errUndrainedUnit` and rolls back.
  - Update the Plan 63 test that pinned G63-08 (search `G63-08` in `internal/records/*_test.go`) to expect the master's rule.
- [ ] **Step 2:** `go test ./internal/records -run 'Master|Undrained|Rollup' -count=1` fails.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** Step-1 tests and `go test ./internal/records -count=1` pass.
- [ ] **Step 5:** Commit `records: master save after roll-up, once per chunk`.

### Task 7: Units and chunks on the API write paths

**Files:**
- Modify: `internal/platform/runtime.go` (`scoped`: unit per request, `EndUnit` before commit), `internal/platform/composite.go`, `internal/platform/composite_graph.go` (unit per graph, `EndUnit` before the graph's savepoint commits), `internal/platform/composite_batch.go` (unit per subrequest), `internal/platform/collections.go` (and the sObject Tree path)
- Create: `internal/records/chunk_retry.go`, `internal/platform/order_paths_test.go`, `internal/platform/master_save_paths_test.go`

**Interfaces:**
- Consumes: Task 2's `BeginUnit`; Task 6's `EndUnit`, `MarkRow`, `ChunkError`, `MasterFailure`.
- Produces: `func RetryChunk(ctx context.Context, tx pgx.Tx, rows int, run func(ctx context.Context, tx pgx.Tx, skip map[int]error) error) (map[int]error, error)`: runs the rows inside one outer savepoint; on `*ChunkError` it rolls back to the savepoint, adds each failure's `Rows` to `skip` with its error, and runs again, at most three attempts (Apex "Bulk DML Exception Handling"); a `*LimitError` fails every row of the unit, no retry.
- Errors on the wire: a master failure is reported on each of its rows like a validation rule today (`errorCode` on REST, `statusCode` on Collections, D62-11).

- [ ] **Step 1: Failing tests:**
  - `TestOrderEveryPath` (table test): with recording functions on every slot and `stageObserved`, run create, update, upsert, delete and undelete through REST sObject, Composite (`allOrNone` true and false), Collections (both), sObject Tree, Composite Graph and Composite Batch; each records `SaveStages` / `DeleteStages` / `UndeleteStages` exactly, and every unit ends drained.
  - `TestGraphUnitsIndependent`: graph 1 runs 100 counted queries through a test slot, graph 2 runs 100 more; both succeed (separate units).
  - `TestLimitFailsWholeUnit`: Collections `allOrNone=false`, three rows, a test slot whose third row exceeds the query limit: every row reports `Too many SOQL queries: 101`; nothing is stored.
  - `TestCollectionsPartialMasterFailureRetries` (Review Focus 2): three rows under one master, the second pushes the total over the master rule; rows 1 and 3 are stored, row 2 reports the rule's error, the master ends at rows 1 + 3.
  - `TestRESTMasterFailure`: REST create of a detail breaking the master rule returns HTTP 400 with the rule's error.
- [ ] **Step 2:** `go test ./internal/platform -run 'OrderEveryPath|GraphUnits|LimitFailsWholeUnit|CollectionsPartialMaster|RESTMasterFailure' -count=1` fails.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** Step-1 tests and `go test ./internal/platform -count=1` pass.
- [ ] **Step 5:** Commit `platform: units, chunks and master failures on every API path`.

### Task 8: Bulk API 2.0 and data load chunks

**Files:**
- Modify: `internal/bulk/ingest.go` (chunk of 200 rows: `MarkRow` per row, `EndChunk` and `records.RetryChunk` at each boundary), `internal/load/records.go`, `internal/load/files_rows.go`, `internal/load/references.go` (`EndChunk` per 200 rows; load mode queues nothing, so the call is a counter reset)
- Test: `internal/bulk/chunk_test.go`, `internal/load/chunk_test.go`

**Interfaces:**
- Consumes: Task 6's `EndChunk`, `MarkRow`; Task 7's `records.RetryChunk`.

- [ ] **Step 1: Failing tests:** `TestBulkChunkBoundaries` (Review Focus 3: 401 detail rows under one master; a recording slot on the master's `after-save-flows` sees 3 calls; a test slot counting one query per row never hits the limit across 401 rows); `TestBulkMasterFailureInChunk` (one bad row in a chunk lands in `failedResults` with the rule's `sf__Error`, the other 199 succeed); `TestLoadNoSlotsNoMasterSave`.
- [ ] **Step 2:** `go test ./internal/bulk ./internal/load -run 'Chunk|MasterFailureInChunk|NoSlots' -count=1` fails.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** Step-1 tests and `go test ./internal/bulk ./internal/load -count=1` pass.
- [ ] **Step 5:** Commit `bulk, load: 200-row chunks`.

### Task 9: The automation API: Query, Save, Delete

**Files:**
- Create: `internal/records/automation.go`, `internal/records/automation_test.go`
- Modify: `internal/records/slots.go` (pass a bound `*Automation`), `internal/records/db_errors.go` or the REST error mapping (`LimitError` → wire)

**Interfaces:**
- Consumes: Task 2's counters and `enter`; Task 5's `Automation`, `SaveMode`.
- Produces:
  - `func (a *Automation) Query(ctx context.Context, mode SaveMode, soql string) (soql.Result, error)`: counts one query and its rows; user mode runs as the principal, system mode with every record readable.
  - `func (a *Automation) Save(ctx context.Context, mode SaveMode, object, id string, data map[string]any) (string, error)`: `id` empty creates; counts one DML statement of one row; runs `maskFull` at depth + 1; user mode includes `access`, system mode drops it; rules run in both.
  - `func (a *Automation) Delete(ctx context.Context, mode SaveMode, object, id string) error`: as `Save`, with `DeleteStages`.
  - `func (a *Automation) EnteredAfterSave(id string) int`: the per-record entry count (for Plan 69).
  - Wire mapping of `*LimitError`: the shape Task 1 observed; if none was observed, HTTP 400, `errorCode` `LIMIT_EXCEEDED`, message as the error, `fields` `[]`, recorded as a gap.
  - Slot functions get no `database` handle: `Automation` is their only way to the data.

- [ ] **Step 1: Failing tests:** `TestAutomationQueryCounts` (100 then 101 through a slot); `TestAutomationSaveCountsAndNests` (150 saves then 151; the caller's own write is not counted); `TestDepthLimitRollsBackChain` (Review Focus 5); `TestSystemModeRunsRules` (a system-mode save that breaks a rule fails with the rule's error); `TestUserModeRefusesNoAccess` (a user-mode save of a record the user cannot edit fails `INSUFFICIENT_ACCESS_OR_READONLY`); `TestSystemModeSkipsAccess`; `TestMasterSaveCountsNothing` (a detail write whose master save runs does not change the counters); `TestLimitErrorWire` (REST body as mapped above); `TestSlotsHaveNoDatabase` (reflection over `SlotFunc`'s parameters: no `database`, `pgx.Tx` or `*pgxpool.Pool`).
- [ ] **Step 2:** `go test ./internal/records ./internal/platform -run 'Automation|DepthLimit|SystemMode|UserMode|MasterSaveCounts|LimitErrorWire|SlotsHaveNoDatabase' -count=1` fails.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** Step-1 tests pass.
- [ ] **Step 5:** Commit `records: automation API with limits, modes and depth`.

### Task 10: Acceptance, docs and close-out

**Files:**
- Create: `compat/clients/node/src/candidate-order-steps.ts`, `compat/clients/node/test/candidate-order-steps.test.ts`; register the steps where `candidate-acceptance-*.ts` lists step groups (follow `candidate-flow-steps.ts` on PR #149 or the Plan 62 rule steps on `main`)
- Modify: `docs/compat/plan-65-order-of-execution.md` (built decisions, deviations), `docs/compat/plan-63-rollup-summary-fields.md` (G63-08 closed by Plan 65), `docs/compatibility.md` (order of execution; the behavior change), `docs/paths/README.md` (Plan 65 status line), `openspec/changes/plan-65-order-of-execution/tasks.md`

- [ ] **Step 1: Failing acceptance unit test:** the step `order/master-rule` deploys a custom master with a roll-up and a validation rule `Total__c > 100`, creates a detail of 150 over REST, expects HTTP 400 with `FIELD_CUSTOM_VALIDATION_EXCEPTION` and the rule's message, then a Collections `allOrNone=false` request of two rows (50, 60) where only the pair breaks the rule: the first row is stored, the second fails; cleanup removes the objects. The unit test checks the step's requests and assertions against a recorded fake, as the existing step tests do.
- [ ] **Step 2:** `npm --prefix compat/clients/node run check` fails on the new test.
- [ ] **Step 3:** Implement the step and the docs. `docs/compatibility.md` says plainly: a detail write can now fail on the master's validation rule (since Plan 65).
- [ ] **Step 4:** `npm --prefix compat/clients/node run check`, `gofmt -l .`, `go vet ./...`, `sh scripts/check-file-size.sh`, `sh scripts/check-dco.sh` all pass.
- [ ] **Step 5:** Commit `docs(plan-65): record, compatibility page and acceptance step`. Then whole-branch review, push `plan-65-order-of-execution`, open the pull request with `Closes #113`; CI runs the acceptance.
