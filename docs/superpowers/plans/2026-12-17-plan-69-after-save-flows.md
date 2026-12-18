# Plan 69 — After-save record-triggered flows: implementation plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Active after-save record-triggered flows (AutoLaunchedFlow, start `triggerType` RecordAfterSave) run in Plan 65's after-save-flows stage on create and update, write related records through the full save pipeline, and count against limits once per element per chunk.

**Architecture:** `internal/flow` accepts the RecordAfterSave start with after-save element rules. `internal/records` gains charge-once DML and applies Plan 65's recursive-save skip (G65-11) on a record's second entry. `internal/flow/run` gains `RunAfterSave` and a `"*"` slot for `StageAfterSaveFlows` that shares listing, ordering and entry conditions with Plan 68's before-save slot. The dry run reports `flow-inactive` only for flows the checker refuses.

**Tech Stack:** Go, PostgreSQL 17, pgx v5, the Node acceptance client (`compat/clients/node`). No new dependency, no migration.

**Spec:** [docs/superpowers/specs/2026-12-17-plan-69-after-save-flows-design.md](../specs/2026-12-17-plan-69-after-save-flows-design.md) ·
**Record:** `docs/compat/plan-69-after-save-flows.md` (Task 1) ·
**Issue:** [#117](https://github.com/occupysaas/salescompel/issues/117)

## Global Constraints

- The record's decisions (Task 1) override the design where they differ; each override cites its observation. Task 1 runs before every code task.
- Approach B (maintainer, 2026-12-17): one interview per flow and record in the slot; each Get, Create, Update and Delete Records element is charged one query or one DML statement per chunk, per save depth, per flow version and element (D69-04); rows count for every record. The charge record is cleared wherever the unit's counters reset (`resetChunk`, each retry attempt, Composite subrequest chunks).
- Delete-triggered flows (`RecordBeforeDelete`) stay refused with `runtime-missing` (maintainer, 2026-12-17). Scheduled paths are refused with `unsupported-option` naming Plan 70.
- A record's second or later after-save entry in one transaction skips assignment rules, auto-response, workflow, escalation, processes, after-save flows, entitlement and roll-ups (D69-03, G65-11), unless Task 1 keeps roll-ups out. The entry count is per transaction and record Id, cleared with the unit's limits, restored on each retry attempt, kept across `sharedLimits` subrequests.
- After-save flows run in system context without sharing (D68-06): record elements use `records.ModeSystem`.
- Order: Plan 68's D68-02a (1–1000, then unordered by the active version's `deployed_at`, then 1001–2000; ties by API name).
- Fault shape: D68-07a's prefix "We can't save this record because the “<flow label>” process failed. Give your Salesforce admin these details. ", code `CANNOT_EXECUTE_FLOW_TRIGGER`; limits `LIMIT_EXCEEDED` with detail `CANNOT_EXECUTE_FLOW_TRIGGER: ` + Plan 67's `limitMessage`, as a `*records.LimitError`. Infrastructure errors pass through unwrapped (Plan 68 final fix).
- `internal/records` must not import `internal/flow`.
- Activation refuses with Plan 66's report shape (`Reason{Element, Name, Code, Message}`) and Plan 67's codes (`unsupported-option`, `runtime-missing`, `invalid-reference`).
- No source file over 500 lines (`sh scripts/check-file-size.sh`). No test compares elapsed time to a limit. Top-level test names unique across packages, no `t.Skip` in gated tests.
- Clean room: documentation and observation only; never read Salesforce or sf CLI source.
- Local checks only: focused `go test` per task, `go vet ./...`, `gofmt -l .`, `sh scripts/check-file-size.sh`, `sh scripts/check-dco.sh <base> HEAD`, and before pushing `npm --prefix compat/clients/node run check`. Database suites one at a time.
- Test database: container `sc-p69-pg` on 127.0.0.1:55469 (memory "Local test database"); `TEST_DATABASE_URL`, `TEST_RECORDS_URL`, `TEST_IDENTITY_URL` as there.
- Every commit `git commit -s` with the session's attribution lines.

## Review Focus

1. **A 200-row Collections create whose flow creates one Task per Opportunity.** Expect: all 200 succeed, 200 Tasks exist, and the unit's DML statement count rises by one for the element. Pinned by `TestAfterSaveCreateChargedOnce` (Task 8).
2. **A flow that updates its own record with Update Records on `$Record`.** Expect: the change is stored, before-save flows and validation run on that second save, and the after-save flow does not run again. Pinned by `TestSelfUpdateRunsOnce` (Task 6).
3. **A flow whose Create Records fails (required field missing) without a fault connector.** Expect: the triggering save fails with the D68-07a shape and nothing the flow wrote remains. Pinned by `TestUnhandledFaultRollsBack` (Task 6).
4. **Two objects whose after-save flows update each other's record.** Expect: the chain stops because each record's second entry skips after-save flows; no depth error, both records stored once. Pinned by `TestMutualFlowsTerminate` (Task 6).
5. **Collections `allOrNone` false where one row's flow faults.** Expect: that row fails, the others succeed, and each surviving row's related record exists exactly once after the replay. Pinned by `TestPartialSuccessNoDuplicateRelated` (Task 8).

---

### Task 1: Observation, compat record, OpenSpec change

Done by the controller (browser or headless Chromium for docs, `sf` for the org); no subagent.

**Files:**
- Create: `docs/compat/plan-69-after-save-flows.md` (layout of `docs/compat/plan-68-before-save-flows.md`), `compat/fixtures/plan-69/` (probe flows as new versions of the five existing definitions, fields, scripts, `observation-log.md`), `openspec/changes/plan-69-after-save-flows/{proposal.md,design.md,tasks.md,specs/flows/spec.md}`

**Interfaces:**
- Produces for later tasks, each as a D69-xxa decision: the after-save element and option list (including whether assignments to `$Record` without Update Records are accepted), what `$Record` holds after save, the self-update re-run behavior, the related-record chain and depth, the bulk outcomes, the exact fault wire strings (REST and Collections), and whether roll-ups follow a flow's self-update (design item 8).

- [ ] **Step 1:** Read the Help pages for after-save flows, triggering record and order of execution; record URLs and access dates.
- [ ] **Step 2:** Deploy probes as new versions of the five existing flow definitions (nothing deleted) and run the design's eight observations. Save scripts and compacted raw responses (no tokens) under `compat/fixtures/plan-69/`.
- [ ] **Step 3:** Write the record: sources, probes, observations table, D69-xxa decisions overriding the design where observed, gaps G69-01…, open questions.
- [ ] **Step 4:** OpenSpec change: one requirement per design goal, scenarios named after Tasks 2–9's tests.
- [ ] **Step 5:** Deactivate every probe; commit `docs(plan-69): observation, compatibility record and OpenSpec change`.

### Task 2: Checker — after-save start and element rules

**Files:**
- Modify: `internal/flow/compile_trigger.go`, `internal/flow/compile_trigger_test.go` (or a new `compile_aftersave_test.go` if the test file would pass 500 lines), `internal/flow/run/register.go`

**Interfaces:**
- Produces: `flow.RegisterType("AutoLaunchedFlow", "RecordAfterSave")`; `Graph.Trigger` filled for after-save flows as for before-save (`Trigger` gains `AfterSave bool`); `$Record` and `$Record__Prior` declared read-only for after-save flows.
- Rules (D69-01, adjusted by Task 1): every element Plan 67 runs for autolaunched flows is allowed; Update Records with `inputReference` `$Record` is allowed and is a real record update (not lowered to assignments); an assignment to a `$Record` or `$Record__Prior` field → `invalid-reference` unless Task 1 says otherwise; `scheduledPaths` → `unsupported-option` with message "Scheduled paths aren't supported yet (Plan 70)"; `RecordBeforeDelete` → `runtime-missing`.
- [ ] **Step 1: Write the failing tests:** `TestAfterSaveStartParsed` (each `recordTriggerType`, filters, formula, change flag, order); `TestAfterSaveRefusals` (table: scheduled path, assignment to `$Record.Name`, to `$Record__Prior.Name`, a screen, a subflow); `TestAfterSaveRecordElements` (Create, Update with filter, Update on `$Record`, Delete, Get compile); `TestBeforeDeleteStillRefused`.
- [ ] **Step 2:** `go test ./internal/flow -run 'AfterSave|BeforeDeleteStill' -count=1` fails. **Step 3:** Implement. **Step 4:** Passes, and `go test ./internal/flow/... -count=1` passes (Plan 68 tests that expected RecordAfterSave to be refused change only their trigger type, keeping their intent).
- [ ] **Step 5:** Commit `flow: after-save start element and element rules`.

### Task 3: Records — charge-once DML

**Files:**
- Modify: `internal/records/automation_batch.go`, `internal/records/save_context.go`, `internal/records/automation_batch_test.go`

**Interfaces:**
- Produces: `func (a *Automation) SaveBatchOnce(ctx context.Context, mode SaveMode, key, object string, rows []BatchRow) ([]BatchResult, error)` and `func (a *Automation) DeleteBatchOnce(ctx context.Context, mode SaveMode, key, object string, ids []string) ([]BatchResult, error)`: as `SaveBatch`/`DeleteBatch`, but the DML statement is charged only the first time `key` is seen at the current depth in this chunk; rows always count. `func (a *Automation) ReserveOnce(key string, queries, statements, rows int) error` for the runner's pre-checks. They share Plan 68's `charged` map and its resets.
- [ ] **Step 1: Write the failing tests:** `TestSaveBatchOnceChargesOnce` (same key twice → 1 statement, rows 2); `TestSaveBatchOnceKeysSeparate` (two keys → 2); `TestDeleteBatchOnceChargesOnce`; `TestBatchOnceResetsPerChunk` (Bulk unit, two chunks → 2); `TestBatchOncePerDepth`.
- [ ] **Step 2:** Fails. **Step 3:** Implement. **Step 4:** `go test ./internal/records -run 'BatchOnce|QueryGroupOnce' -count=1` passes.
- [ ] **Step 5:** Commit `records: charge-once DML for flow record elements`.

### Task 4: Records — recursive-save skip

**Files:**
- Modify: `internal/records/pipeline.go` (a `maskRecursiveSave` or equivalent applied per save), `internal/records/pipeline_save.go`, `internal/records/save_context.go` (entry count reset with limits), `internal/records/chunk_retry.go`; tests beside them

**Interfaces:**
- Produces: on a record's second or later after-save entry (`saveContext.entered(id) > 1`), the save runs without `StageAssignmentRules`, `StageAutoResponseRules`, `StageWorkflowRules`, `StageEscalationRules`, `StageProcesses`, `StageAfterSaveFlows`, `StageEntitlementRules` and `StageRollups` (roll-ups stay if Task 1 says so). `saveContext.entries` is cleared in `resetChunk` unless `sharedLimits`, and restored per retry attempt (already cloned in `chunk_retry.go`).
- [ ] **Step 1: Write the failing tests:** `TestRecursiveSaveSkipsLaterStages` (a slot registered for `StageAfterSaveFlows` and `StageWorkflowRules` on a test object saves its own record again through `Automation.Save`: each slot runs once; `StageBeforeSaveFlows` and `StageValidate` slots run twice); `TestEntriesResetPerBulkChunk`; `TestEntriesKeptAcrossSharedSubrequests`; existing stage tests that re-save a record updated to the skip.
- [ ] **Step 2:** Fails. **Step 3:** Implement. **Step 4:** `go test ./internal/records -count=1` passes.
- [ ] **Step 5:** Commit `records: skip later stages on a record's recursive save`.

### Task 5: Executor — after-save run for one record

**Files:**
- Create: `internal/flow/run/aftersave_run.go`, `internal/flow/run/aftersave_run_test.go`
- Modify: `internal/flow/run/records.go` (record elements in triggered runs use `SaveBatchOnce`/`DeleteBatchOnce`/`QueryGroupOnce` with key `<flow api name>#<version>#<element name>`, `ReserveOnce` for pre-checks)

**Interfaces:**
- Consumes: Task 2 `Graph.Trigger`, Task 3 charge-once API, Plan 68 `RunRecord`'s runner setup.
- Produces: `func RunAfterSave(ctx context.Context, a *records.Automation, q formula.Querier, g *flow.Graph, key string, rec, prior map[string]any, now time.Time) error` — one interview with read-only `$Record` = `rec` and `$Record__Prior` = `prior` (nil on create). Bare errors as `RunRecord`: unhandled limit → `*records.LimitError{Message: limitMessage}`; other unhandled fault → `*FlowError{Code: "CANNOT_EXECUTE_FLOW_TRIGGER", Message: <fault message>}`; a record element's row error is the fault message (Task 1's strings); infrastructure errors unchanged.
- [ ] **Step 1: Write the failing tests:** `TestRunAfterSaveCreatesRelated` (Create Records of a Task with `WhatId` = `$Record.Id`); `TestRunAfterSaveUpdatesFiltered` (Update Records with a filter on `$Record.AccountId`); `TestRunAfterSaveChargedOnce` (two calls, same key, one unit → one DML statement, two rows); `TestRunAfterSaveRowFault` (Create missing a required field → `*FlowError` with the record's error message); `TestRunAfterSaveFaultConnector` (same with a fault connector → no error, `$Flow.FaultMessage` set).
- [ ] **Step 2:** Fails. **Step 3:** Implement on the existing runner (one member, `records.ModeSystem`). **Step 4:** `go test ./internal/flow/run -count=1` passes.
- [ ] **Step 5:** Commit `flow/run: run an after-save interview for one record`.

### Task 6: The after-save slot

**Files:**
- Create: `internal/flow/run/aftersave.go`, `internal/flow/run/aftersave_test.go`
- Modify: `internal/flow/run/beforesave_list.go` (list both trigger types once per transaction and catalog; rename to `triggered_list.go` if that reads better), `internal/flow/run/beforesave.go` (share entry conditions and error wrapping)

**Interfaces:**
- Consumes: Tasks 2–5; `records.RegisterSlot(records.StageAfterSaveFlows, "*", fn)` in `run`'s `init`.
- Behavior: skip when the op isn't create/update or the row is a master save; list the object's active after-save flows (one listing shared with before-save per transaction and catalog), order per D68-02a, check entry conditions against the stored record and the prior one, call `RunAfterSave` per matching flow with the stored record, wrap errors as `beforeSaveError` does (prefix with the version label; limit → `*records.LimitError`; infrastructure errors unchanged).
- [ ] **Step 1: Write the failing tests** (database, flows activated in the test tenant): `TestAfterSaveRunsOnCreateAndUpdate`; `TestAfterSaveEntryConditions` (with and without the change flag); `TestAfterSaveOrder`; `TestAfterSaveSeesStoredRecord` (`$Record.Id`, `CreatedDate`, a before-save flow's change); `TestSelfUpdateRunsOnce` (Review Focus 2); `TestUnhandledFaultRollsBack` (Review Focus 3); `TestMutualFlowsTerminate` (Review Focus 4); `TestAfterSaveNoFlowsNoCost`.
- [ ] **Step 2:** Fails. **Step 3:** Implement. **Step 4:** `go test ./internal/flow/... -count=1` and `go test ./internal/records -count=1` pass.
- [ ] **Step 5:** Commit `flow/run: after-save flows in the save order`.

### Task 7: Dry run — `flow-inactive` only for refused flows

**Files:**
- Modify: `internal/dryrun/flow.go`, `internal/dryrun/rules.go`; tests beside them

**Interfaces:**
- Behavior (D69-06): an active Flow or FlowDefinition whose version the checker accepts with the target catalog (autolaunched, RecordBeforeSave, RecordAfterSave) gets no `flow-inactive` item; any other active flow keeps `flow-inactive` with the checker's reasons (`flowReasons`).
- [ ] **Step 1: Write the failing tests:** `TestDryRunAcceptedFlowsNotInactive` (an active before-save and an active after-save flow → no `flow-inactive`); `TestDryRunRefusedFlowStillInactive` (an active screen flow and an active before-delete flow → `flow-inactive` with a reason).
- [ ] **Step 2:** Fails. **Step 3:** Implement. **Step 4:** `go test ./internal/dryrun -count=1` passes.
- [ ] **Step 5:** Commit `dryrun: report flow-inactive only for flows the runtime refuses`.

### Task 8: Write paths

**Files:**
- Create: `internal/platform/after_save_flows_test.go` (split by path family if it passes 500 lines)

**Interfaces:**
- Consumes: Task 6 (platform already imports `flow/run`).
- [ ] **Step 1: Write the failing tests** with an after-save flow on Opportunity that creates a Task (`WhatId` = the Opportunity, Subject from its Name) and updates its Account's Description: `TestAfterSaveRest` (create and PATCH); `TestAfterSaveCollections`; `TestAfterSaveComposite`; `TestAfterSaveBulk` (400 rows, two chunks, each chunk charges each element once); `TestAfterSaveCreateChargedOnce` (Review Focus 1); `TestPartialSuccessNoDuplicateRelated` (Review Focus 5); `TestAfterSaveDataLoadRunsNoFlow`.
- [ ] **Step 2:** Fails where behavior is missing. **Step 3:** Fix what the tests expose (in Tasks 3–6's files). **Step 4:** `go test ./internal/platform -run 'AfterSave|PartialSuccessNoDuplicate' -count=1` passes.
- [ ] **Step 5:** Commit `platform: after-save flows on every write path`.

### Task 9: Acceptance, docs, close-out

**Files:**
- Create: `compat/clients/node/src/candidate-after-save-steps.ts`, `compat/fixtures/plan-69/acceptance/P69_After_Save.flow-meta.xml` (standard fields only)
- Modify: `compat/clients/node/src/candidate-flow-steps.ts` (register `flows/after-save` after `flows/before-save`), `compat/clients/node/test/candidate-acceptance-contract.test.ts`, `docs/compat/plan-69-after-save-flows.md` (Built section, deviations, gaps), `docs/compatibility.md`, `docs/compat/plan-65-order-of-execution.md` (G65-10 and G65-11 now applied), `openspec/changes/plan-69-after-save-flows/tasks.md`, `docs/paths/README.md` (Plan 69 in review)

- [ ] **Step 1:** Acceptance step: deploy the after-save fixture to the candidate under a run-unique name, activate it, create an Opportunity, assert the related Task exists; deactivate and delete flow and records in cleanup.
- [ ] **Step 2:** `npm --prefix compat/clients/node run check` passes.
- [ ] **Step 3:** Docs: `docs/compatibility.md` says before- and after-save record-triggered flows run on every write path; scheduled paths, delete-triggered and screen flows don't yet; lists the gaps.
- [ ] **Step 4:** `gofmt -l . && go vet ./... && sh scripts/check-file-size.sh && sh scripts/check-dco.sh <base> HEAD`; commit `docs(plan-69): acceptance step, compatibility and close-out`.
