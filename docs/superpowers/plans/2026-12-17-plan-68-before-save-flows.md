# Plan 68 — Before-save record-triggered flows: implementation plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Active fast field update flows (AutoLaunchedFlow, start `triggerType` RecordBeforeSave) run in Plan 65's before-save-flows stage on create and update, with entry conditions, `$Record`/`$Record__Prior`, ordering, and a Get Records charged once per chunk.

**Architecture:** `internal/flow` learns the record-triggered start element, `$Record`/`$Record__Prior` resources, the before-save element rules and `IsChanged`. `internal/records` gains a charge-once query group and automation-supplied slot writes. `internal/flow/run` gains a single-record entry point and registers a `"*"` slot for `StageBeforeSaveFlows` that finds, orders, filters and runs the object's active before-save flows and writes their `$Record` changes through `SlotRow.Set`.

**Tech Stack:** Go, PostgreSQL 17, pgx v5, the Node acceptance client (`compat/clients/node`). No new dependency, no migration.

**Spec:** [docs/superpowers/specs/2026-12-17-plan-68-before-save-flows-design.md](../specs/2026-12-17-plan-68-before-save-flows-design.md) ·
**Record:** `docs/compat/plan-68-before-save-flows.md` (Task 1) ·
**Issue:** [#116](https://github.com/occupysaas/salescompel/issues/116)

## Global Constraints

- The record's decisions (Task 1) override the design where they differ; each override cites its observation.
- Approach B (maintainer, 2026-12-17): one interview per record in the slot; a Get Records element is charged one query per chunk, per save depth, per flow version and element (D68-05). The charge record is cleared wherever the unit's query counter is reset (`resetChunk`, each retry attempt), and also on Composite subrequest chunks.
- No before-save flow runs on a roll-up master save (D68-08, maintainer 2026-12-17). The difference, if Task 1 observes one, is a gap with a follow-up issue; Plan 65's master save is not changed.
- Before-save flows run in system context without sharing: Get Records uses `records.ModeSystem`; `$Record` fields the flow sets skip the user's edit access (D68-06).
- Order: `triggerOrder` ascending, flows without one after, then API name ascending (D68-02), unless Task 1 records otherwise.
- `internal/records` must not import `internal/flow`.
- Activation refuses with Plan 66's report shape (`Reason{Element, Name, Code, Message}`) and Plan 67's codes (`unsupported-option`, `runtime-missing`, `invalid-reference`).
- No source file over 500 lines (`sh scripts/check-file-size.sh`). No test compares elapsed time to a limit.
- Clean room: documentation and observation only; never read Salesforce or sf CLI source.
- Local checks only: focused `go test` per task, `go vet ./...`, `gofmt -l .`, `sh scripts/check-file-size.sh`, `sh scripts/check-dco.sh`, and before pushing `npm --prefix compat/clients/node run check`. Database suites one at a time.
- Test database: container `sc-p68-pg` on 127.0.0.1:55468 (memory "Local test database"); `TEST_DATABASE_URL`, `TEST_RECORDS_URL`, `TEST_IDENTITY_URL` as there.
- Every commit `git commit -s` with the session's attribution lines.

## Review Focus

1. **A flow sets a field that a formula field, a validation rule or a derived value reads** (Stage → Probability). Expect: the stored and returned values follow the flow's value (D65-01). Pinned by `TestBeforeSaveDerivedValuesFollow` (Task 7).
2. **An update that leaves a "only when updated to meet the condition" flow's condition true** (true before, true after). Expect: the flow doesn't run; the same update from false to true runs it. Pinned by `TestRequireChangeToMeet` (Task 6).
3. **Two flows on one object, the second reads a field the first set.** Expect: the second sees the first's value and its own write wins. Pinned by `TestFlowsSeeEarlierChanges` (Task 6).
4. **A 200-record Collections update with a Get Records flow.** Expect: all 200 succeed and the unit's query count rises by one. Pinned by `TestBulkLookupChargedOnce` (Task 7).
5. **A field the active flow uses is deleted afterwards.** Expect: saves of that object fail with the record's fault shape and the message `The flow can't run: ` + the checker's reasons (D67-11a); no panic; other objects unaffected. Pinned by `TestDeletedFieldFailsSave` (Task 6).

---

### Task 1: Observation, compat record, OpenSpec change

Done by the controller (browser and `sf`); no subagent.

**Files:**
- Create: `docs/compat/plan-68-before-save-flows.md` (layout of `docs/compat/plan-67-flow-runtime.md`), `compat/fixtures/plan-68/` (probe flows, permission set, scripts), `openspec/changes/plan-68-before-save-flows/{proposal.md,design.md,tasks.md,specs/flows/spec.md}`

**Interfaces:**
- Produces for later tasks: the allowed-element list, the stored shape of filters/`filterFormula`/`doesRequireRecordChangedToMeetCriteria`, the ordering rule, the bulk outcomes, and the exact fault wire strings (REST and Collections) — each as a D68-xxa decision.

- [ ] **Step 1:** Read the Help and Metadata API pages for record-triggered flows (`FlowStart`, before-save element limits, `$Record__Prior`, order of execution) in Chrome; record URLs and access dates.
- [ ] **Step 2:** The org allows five AutoLaunchedFlow flows; list them. **Ask the maintainer before deleting any** Plan 65 probe flow (fixtures stay in `compat/fixtures/plan-65/`).
- [ ] **Step 3:** Deploy probes and run the design's seven observations (design, "Task 1: observation"), adding: a fault connector on a Get Records that crosses the query limit, and a field the user can't edit. Save scripts and raw responses (no tokens) under `compat/fixtures/plan-68/`.
- [ ] **Step 4:** Write the record: sources, observations table, D68-xxa decisions overriding the design where observed, gaps G68-01…, open questions.
- [ ] **Step 5:** OpenSpec change: one requirement per design goal, scenarios named after Tasks 2–8's tests.
- [ ] **Step 6:** Deactivate every probe; commit `docs(plan-68): observation, compatibility record and OpenSpec change`.

### Task 2: Checker — record-triggered start, `$Record`, before-save rules

**Files:**
- Create: `internal/flow/compile_trigger.go`, `internal/flow/compile_trigger_test.go`
- Modify: `internal/flow/graph.go` (`Graph.Trigger`), `internal/flow/compile.go` (start options, element gate), `internal/flow/run/register.go` (register the type)

**Interfaces:**
- Produces:
  - `type Trigger struct{ Object string; OnCreate, OnUpdate bool; Filters []Condition; FilterLogic string; Formula *FormulaRef; RequireChange bool; Order *int }` and `Graph.Trigger *Trigger` (nil for non-triggered flows). `Filters` reuse `Condition` with `Left` a `$Record` field path (`$Record.StageName`).
  - Resources `$Record` (writable, `value.Type{Kind: KRecord, Object: trigger object}`) and `$Record__Prior` (read-only, same type) declared in `Graph.Resources` for triggered flows.
  - `flow.RegisterType("AutoLaunchedFlow", "RecordBeforeSave")` in `run/register.go`.
- Rules: `recordTriggerType` Create, Update, CreateAndUpdate; `object` must exist in the catalog (with a catalog; without one, deferred like other catalog checks); scheduled paths, `schedule`, unknown start children → `unsupported-option`. Allowed element kinds per Task 1 (working list: assignments, decisions, loops, recordLookups, formulas, textTemplates, variables, constants, recordUpdates only with `inputReference` `$Record`); any other → `unsupported-option` naming the element ("<kind> isn't supported in before-save flows"). Assignment to `$Record__Prior.*`, or to a `$Record` field that is formula, auto number, not updateable or unknown → `invalid-reference`.
- [ ] **Step 1: Write the failing tests:** `TestBeforeSaveStartParsed` (each `recordTriggerType`, filters with custom logic, formula, `RequireChange`, `triggerOrder` 5 and absent); `TestBeforeSaveRefusals` (table: recordCreates, recordDeletes, recordUpdates of another variable, actionCalls, subflows, screens, scheduledPaths, assignment to `$Record__Prior.Name`, to a formula field, to `Id`); `TestBeforeSaveRecordResources` (`$Record.Name` in a formula and a decision compile); `TestAfterSaveStillRefused` (`RecordAfterSave` → `runtime-missing`).
- [ ] **Step 2:** `go test ./internal/flow -run 'BeforeSave|AfterSaveStill' -count=1` fails. **Step 3:** Implement. **Step 4:** Passes, and `go test ./internal/flow/... -count=1` passes (Plan 66/67 tests that expected RecordBeforeSave to be refused change only their fixture's trigger type, keeping their intent).
- [ ] **Step 5:** Commit `flow: before-save start element, $Record and element rules`.

### Task 3: `IsChanged` and prior-value formulas

**Files:**
- Modify: `internal/flow/value/` (operator), `internal/flow/compile_logic.go` (allow in triggered flows), `internal/formula/` (flow context: `ISCHANGED`, `PRIORVALUE`, `ISNEW`), tests beside them

**Interfaces:**
- Consumes: Task 2's `$Record`/`$Record__Prior`.
- Produces: condition operator `IsChanged` (right operand Boolean) on a `$Record` field: true when the field's value differs from `$Record__Prior`'s (on create: false). In flow formulas of a triggered flow, `ISCHANGED({!$Record.F})`, `PRIORVALUE({!$Record.F})` and `ISNEW()` read the `$Record__Prior` parameter; in a non-triggered flow they stay refused with `CodeFunctionContext`.
- [ ] **Step 1: Write the failing tests:** `TestIsChangedOperator` (update changed/unchanged, create, Null to value); `TestPriorFormulasInFlow` (each function on create and update, via `EvalParams`); `TestPriorFormulasRefusedOutsideTrigger`; Plan 67's `IsChanged` refusal tests now expect refusal only in non-triggered flows.
- [ ] **Step 2:** Fails. **Step 3:** Implement. **Step 4:** `go test ./internal/flow/... ./internal/formula -count=1` passes.
- [ ] **Step 5:** Commit `flow: IsChanged and prior-value formulas in record-triggered flows`.

### Task 4: Records — charge-once queries and automation-supplied slot writes

**Files:**
- Modify: `internal/records/save_context.go`, `internal/records/automation_batch.go`, `internal/records/slots.go`, tests beside them

**Interfaces:**
- Produces:
  - `func (a *Automation) QueryGroupOnce(ctx context.Context, mode SaveMode, key string, texts []string) ([]soql.Result, error)`: as `QueryGroup`, but charges the query only the first time `key` is seen in this unit at the current depth; rows always count (D65-04).
  - `saveContext.charged map[chargeKey]bool` with `chargeKey{depth int; key string}`, cleared in `resetChunk` (also when `sharedLimits`) and on each retry attempt.
  - `SlotRow.SetAutomation(field string, value any) error` (or a `Set` option): writes like `Set` but records the field as automation-supplied, so edit-access checks after the slot skip it; read access still hides it from the response (D68-06).
  - `func (a *Automation) FlowTx() pgx.Tx`: the bound transaction, documented "for reading flow definitions only", so the slot can call `flow.ListActive`/`flow.Active`.
- [ ] **Step 1: Write the failing tests:** `TestQueryGroupOnceChargesOnce` (same key twice → 1 query; two keys → 2; rows from both counted); `TestQueryGroupOnceResetsPerChunk` (Bulk unit, two chunks → charged twice); `TestQueryGroupOncePerDepth`; `TestSlotSetAutomationSkipsEditAccess` (user without edit on `Account.Rating`: `Set` fails the save, `SetAutomation` stores it; the response hides a field the user can't read).
- [ ] **Step 2:** Fails. **Step 3:** Implement. **Step 4:** `go test ./internal/records -run 'QueryGroupOnce|SlotSetAutomation|Slot' -count=1` passes.
- [ ] **Step 5:** Commit `records: charge-once query groups and automation-supplied slot writes`.

### Task 5: Executor — one record per run

**Files:**
- Create: `internal/flow/run/trigger.go`, `internal/flow/run/trigger_test.go`
- Modify: `internal/flow/run/records.go` (Get Records in triggered runs uses `QueryGroupOnce` with key `<flow api name>#<version>#<element name>`)

**Interfaces:**
- Consumes: Task 2 `Graph.Trigger`, Task 4 `QueryGroupOnce`.
- Produces: `func RunRecord(ctx context.Context, a *records.Automation, q formula.Querier, g *flow.Graph, key string, rec, prior map[string]any, now time.Time) (changes map[string]any, err error)` — runs one interview with `$Record` = `rec`, `$Record__Prior` = `prior` (nil on create); returns the `$Record` fields whose final value differs from `rec`, in the shape a request sends. An unhandled fault returns `*FlowError{Code, Message}` with Task 1's wire strings; a limit returns `*records.LimitError`.
- [ ] **Step 1: Write the failing tests:** `TestRunRecordAssigns` (set Rating from Industry; unchanged fields absent from `changes`); `TestRunRecordPrior` (decision on `$Record__Prior.StageName`); `TestRunRecordLookupChargedOnce` (two calls with the same key in one unit → one query); `TestRunRecordFault` (Get Records on a deleted field → `*FlowError` with the recorded message); `TestRunRecordFaultConnector` (limit crossed → fault path, `$Flow.FaultMessage` set, save continues).
- [ ] **Step 2:** Fails. **Step 3:** Implement on the existing runner (one member; `mode` `records.ModeSystem`). **Step 4:** `go test ./internal/flow/run -count=1` passes.
- [ ] **Step 5:** Commit `flow/run: run a record-triggered interview for one record`.

### Task 6: The before-save slot

**Files:**
- Create: `internal/flow/run/beforesave.go`, `internal/flow/run/beforesave_test.go`

**Interfaces:**
- Consumes: Tasks 2–5; `records.RegisterSlot(records.StageBeforeSaveFlows, "*", fn)` in `run`'s `init`.
- Behavior: skip when the row isn't writable (master save, D68-08) or the op isn't create/update; list the object's active RecordBeforeSave flows once per transaction and catalog (cache in the unit's context), compile each active version against the current catalog (a compile failure is a fault: `The flow can't run: ` + reasons joined with `; `); order per Global Constraints; for each flow whose trigger matches the op and whose entry condition passes (with `RequireChange`: prior fails and new passes), call `RunRecord` with the row's current values and apply `changes` through `SetAutomation`, so the next flow sees them.
- [ ] **Step 1: Write the failing tests** (database, flows activated in the test tenant): `TestBeforeSaveRunsOnCreateAndUpdate` (Create-only, Update-only, both); `TestEntryConditions` (and, or, custom logic, formula); `TestRequireChangeToMeet` (Review Focus 2); `TestFlowsSeeEarlierChanges` (Review Focus 3) and `TestFlowOrder` (orders 2, 1, none, names B/A); `TestDeletedFieldFailsSave` (Review Focus 5); `TestMasterSaveRunsNoFlow` (roll-up change on a master with an active flow: the flow's field is untouched); `TestNoFlowsNoCost` (an object without flows adds no query).
- [ ] **Step 2:** Fails. **Step 3:** Implement. **Step 4:** `go test ./internal/flow/... -count=1` and `go test ./internal/records -count=1` pass.
- [ ] **Step 5:** Commit `flow/run: before-save flows in the save order`.

### Task 7: Write paths

**Files:**
- Create: `internal/platform/before_save_flows_test.go` (split by path family if it passes 500 lines)

**Interfaces:**
- Consumes: Task 6 (platform already imports `flow/run`).
- [ ] **Step 1: Write the failing tests** with one fast field update flow on Opportunity (Stage Closed Won → Description and a `Rating`-like field) and one with a Get Records: `TestBeforeSaveRest` (create and PATCH); `TestBeforeSaveCollections` (`allOrNone` false with one faulting row: only that row fails, with Task 1's error shape); `TestBeforeSaveComposite`; `TestBeforeSaveBulk` (400 rows, two chunks); `TestBulkLookupChargedOnce` (Review Focus 4); `TestBeforeSaveDerivedValuesFollow` (Review Focus 1: Probability, a formula field, a validation rule that the flow's value satisfies); `TestBeforeSaveHiddenField` (field the user can't read is set and not returned); `TestDataLoadRunsNoFlow`.
- [ ] **Step 2:** Fails where behavior is missing. **Step 3:** Fix what the tests expose (in Tasks 4–6's files). **Step 4:** `go test ./internal/platform -run 'BeforeSave|BulkLookup|DataLoadRunsNoFlow' -count=1` passes.
- [ ] **Step 5:** Commit `platform: before-save flows on every write path`.

### Task 8: Acceptance, docs, close-out

**Files:**
- Create: `compat/clients/node/src/candidate-before-save-steps.ts`
- Modify: `compat/clients/node/src/candidate-flow-steps.ts` (register `flows/before-save`), `compat/clients/node/test/candidate-acceptance-contract.test.ts`, `docs/compat/plan-68-before-save-flows.md` (built decisions, deviations, gaps incl. the master save), `docs/compatibility.md`, `docs/paths/README.md` (Plan 68 status), `docs/compat/plan-67-flow-runtime.md` (`IsChanged` no longer refused in triggered flows), `openspec/changes/plan-68-before-save-flows/tasks.md`

- [ ] **Step 1:** Acceptance step: deploy the `compat/fixtures/plan-68` fast field update flow to the candidate, activate it, create and update records, assert stored values; deactivate and delete in cleanup.
- [ ] **Step 2:** `npm --prefix compat/clients/node run check` passes.
- [ ] **Step 3:** Docs: `docs/compatibility.md` says before-save record-triggered flows run on every write path; after-save, scheduled and screen flows don't yet; lists the gaps. If Task 1 observed that Salesforce runs before-save flows on a roll-up master save, open the follow-up issue and cite it in the gap.
- [ ] **Step 4:** `gofmt -l . && go vet ./... && sh scripts/check-file-size.sh && sh scripts/check-dco.sh`; commit `docs(plan-68): acceptance step, compatibility and close-out`.
