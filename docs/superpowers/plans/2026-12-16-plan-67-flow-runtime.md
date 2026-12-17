# Plan 67 — Flow runtime core: implementation plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Active autolaunched flows run through `POST /services/data/v65.0/actions/custom/flow/{name}`: up to 2000 interviews per call in one transaction, record elements bulkified across interviews, writes through the Plan 65 save order, Salesforce's limits, faults, partial success and result shapes.

**Architecture:** `internal/flow` gains the checker (`Compile`: XML → immutable `Graph`, every element and option checked against the tenant catalog) and `internal/flow/value` (flow values and operators). `internal/flow/run` is the executor: interviews step through the graph; interviews waiting at the same record element run it once as a group through `records.Automation`. `internal/formula` learns flow merge fields. `internal/platform` serves the actions API.

**Tech Stack:** Go (`go.mod`), PostgreSQL 17, pgx v5, the Node acceptance client (`compat/clients/node`). No new dependency, no migration.

**Spec:** [docs/superpowers/specs/2026-12-16-plan-67-flow-runtime-design.md](../specs/2026-12-16-plan-67-flow-runtime-design.md) ·
**Record:** [docs/compat/plan-67-flow-runtime.md](../../compat/plan-67-flow-runtime.md) (observations 1–14, D67-xxa decisions, G67-01…09, Q67-01…03) ·
**Issue:** [#115](https://github.com/occupysaas/salescompel/issues/115)

## Global Constraints

- The record's decisions override the design where they differ (D67-02a, D67-06a–c, D67-07a, D67-08a, D67-09a–c).
- No source file over 500 lines (`sh scripts/check-file-size.sh`).
- No test compares elapsed time to a limit; waits use deadlines of seconds (AGENTS.md, "Timing in tests").
- Limits are Plan 65's counters: SOQL 100, query rows 50,000, DML statements 150, DML rows 10,000. A grouped Get Records counts one query; a grouped Create/Update/Delete counts one statement and one row per record; a filtered Update or Delete counts one query too.
- Guards: 1,000,000 element executions per call; 215 MB estimated interview size. Both fail the whole call like an unhandled limit.
- Wire strings, exact:
  - unhandled limit: `statusCode` `LIMIT_EXCEEDED`, `message` `<b>Limit Exceeded</b><br>You or your organization has exceeded the maximum limit for this feature.`
  - other interviews of that call: `UNKNOWN_EXCEPTION`, `This interview has been terminated as another interview in the same bulk execution request failed with the following error: ` + the first error's message
  - caught limit `$Flow.FaultMessage`: the Plan 65 message, e.g. `Too many SOQL queries: 101`
  - unknown/inactive/record-triggered flow: HTTP 400, `MISSING_RECORD`, `Action name not found: <name>`
  - more than 2000 inputs: HTTP 400, every result `UNKNOWN_EXCEPTION` `Cannot specify more than 2000 requests`
  - bad input name: `INVALID_INPUT` `The flow doesn't have a variable with the name "<name>", or the variable isn't available for input.`; bad type: `INVALID_INPUT` `The input parameter "<name>" can't accept values of type <JSONType>.` (`String`, `Boolean`, `Number`, `Object`, `Array`)
  - unhandled DML failure: `<CODE>` and `This error occurred when the flow tried to <verb> records: <CODE>: <record service message>. You can look up ExceptionCode values in the SOAP API Developer Guide.` with verb `create`, `update`, `delete` (observed for `create` only; the others follow it) and `look up` for Get Records (unobserved; listed as a deviation risk in the record); the fault message is the same text with the guide name as `<a href='https://developer.salesforce.com/docs/atlas.en-us.api.meta/api/sforce_api_calls_concepts_core_data_objects.htm#'>SOAP API Developer Guide</a>`.
- Result object keys and values: `actionName`, `errors` (null on success, else `[{statusCode,message,fields:[]}]`), `expectedError:false`, `invocationId:null`, `isSuccess`, `outcome:null`, `outputValues`, `sortOrder:-1`, `version:1`. `outputValues` on success has every output variable (Null → `null`) plus `Flow__InterviewGuid` and `Flow__InterviewStatus:"Finished"`; on failure only `{"Flow__InterviewStatus":"Error"}`; for a 400 lookup failure `null`. HTTP 200 when any interview succeeds or `inputs` is empty, else 400.
- Run mode: absent or `DefaultMode` → `records.ModeUser`; `SystemModeWithSharing` → `records.ModeSystemWithSharing`; `SystemModeWithoutSharing` → `records.ModeSystem`.
- Activation refuses with Plan 66's report shape (`Reason{Element, Name, Code, Message}`); new code `unsupported-option` with message `<option> isn't supported in flows yet`.
- Local checks only: focused `go test` per task, `go vet ./...`, `gofmt -l .`, `sh scripts/check-file-size.sh`, `sh scripts/check-dco.sh`, and before pushing `npm --prefix compat/clients/node run check`. No acceptance script, Playwright or full `go test ./...`.
- Test database: container `sc-p67-pg` on 127.0.0.1:55467 (memory "Local test database"); `TEST_DATABASE_URL`, `TEST_RECORDS_URL`, `TEST_IDENTITY_URL` as there.
- Every commit `git commit -s` with the session's attribution lines.

## Review Focus

1. **A flow that loops forever without touching records** (a decision cycle). Expect: the call stops at 1,000,000 steps, every interview fails with the unhandled-limit shape, nothing is written. Pinned by `TestRunawayLoopStops` (Task 7).
2. **A field an active flow uses is deleted afterwards.** Expect (D67-11a): the call answers HTTP 400 and each interview fails with `statusCode` `UNKNOWN_EXCEPTION`, the message `The flow can't run: ` followed by the checker's reason messages joined with `; `, and only `Flow__InterviewStatus: Error` in its outputs; no panic, other flows unaffected. Pinned by `TestDeletedFieldFailsAtRun` (Task 8).
3. **2000 inputs, each running one Get Records.** Expect: one counted query, 2000 results in input order. Pinned by `TestTwoThousandInterviewsOneQuery` (Task 8).
4. **A fault inside a loop iteration.** Expect: that iteration's interview takes the fault path, the other interviews' rows of the grouped write are saved. Pinned by `TestGroupedWriteFaultOneInterview` (Task 8).
5. **Number scale.** Expect: a Number(2) input 1.234 shows as `1.23` in a text template, a formula `{!n} * 2` gives 2.47, the output is rounded to scale (observation 4). Pinned by `TestScaleAppliesOnShowAndOutput` (Task 7).

---

### Task 1: Operator lists, OpenSpec change

**Files:**
- Modify: `docs/compat/plan-67-flow-runtime.md` (answer Q67-01)
- Create: `openspec/changes/plan-67-flow-runtime/{proposal.md,design.md,tasks.md,specs/flows/spec.md}` (layout of `openspec/changes/plan-38-opportunities/`)

**Interfaces:**
- Produces: the exact lists of `FlowAssignmentOperator` and `FlowComparisonOperator` values, each marked supported or refused, that Tasks 2 and 3 implement.

- [ ] **Step 1:** Read the Metadata API reference for `Flow` (types `FlowAssignmentItem`, `FlowCondition`, `FlowRecordFilter`) in Chrome. If the new developer site has no page, use the Metadata API PDF (Plan 20's source). Record URL, access date and version. Clean room: documentation only.
- [ ] **Step 2:** In the record, replace Q67-01 with a table: operator, applies to (assignment/condition/record filter), supported, or refused with the plan owning it (`IsChanged`, `WasSet`, `WasSelected`, `WasVisited` → Plans 68/72). Default: every operator whose meaning needs no trigger or screen is supported.
- [ ] **Step 3:** OpenSpec change: one requirement per design goal, scenarios named after the tests of Tasks 2–10.
- [ ] **Step 4:** `sh scripts/check-dco.sh`; commit `docs(plan-67): operator lists and OpenSpec change`.

### Task 2: Flow values and operators

**Files:**
- Create: `internal/flow/value/value.go`, `internal/flow/value/ops.go`, `internal/flow/value/json.go`, tests beside them

**Interfaces:**
- Produces:
  - `type Kind int`: `String`, `Number`, `Currency`, `Boolean`, `Date`, `DateTime`, `Picklist`, `Multipicklist`, `Record`.
  - `type Type struct{ Kind Kind; Collection bool; Object string; Scale int }`.
  - `type Value struct` (unexported fields); `func Null(t Type) Value`; `func (v Value) IsNull() bool`; constructors `Text(string)`, `Num(decimal string)`, `Bool(bool)`, `Date(string)`, `DateTime(time.Time)`, `Rec(object string, fields map[string]any)`, `List(t Type, items []Value)`. Numbers are exact decimals (`math/big.Rat` or the repo's decimal type), never float64.
  - `func FromJSON(t Type, name string, raw json.RawMessage) (Value, *InputError)`; `type InputError struct{ Message string }`.
  - `func (v Value) Wire(t Type) any`: output form; Number/Currency rounded half up to `t.Scale`.
  - `func (v Value) Text(t Type) string`: merge-field form (Null → `""`, Number at scale).
  - `func Compare(op string, l, r Value) (bool, error)`; `func Assign(op string, target, operand Value) (Value, error)`; op strings exactly as Task 1's lists.
  - `func FromField(f metadata.Field, raw any) Value` and `func (v Value) Field(f metadata.Field) any` for record I/O.
- [ ] **Step 1: Write the failing tests:**
  - `TestNullDistinctFromEmpty`: `Compare("IsNull", Text(""), Bool(true))` false; `Compare("EqualTo", Text(""), Text(""))` true; `Compare("IsNull", Null(String), Bool(true))` true.
  - `TestAddOnNull`: `Assign("Add", Null(Number), Num("1"))` = 1; `Assign("Add", Null(String), Text("x"))` = `"x"`.
  - `TestScaleOnWireAndText`: `Num("1.234")` with Scale 2: `Wire` 1.23, `Text` `"1.23"`; internal value unchanged (`Assign("Add", v, Num("2.5"))` then `Wire` = 3.73).
  - `TestFromJSONTypes`: `"abc"` and `"4.5"` for Number → `InputError` `The input parameter "inN" can't accept values of type String.`; `null` → Null; `1.5` → Num.
  - one table test per supported operator from Task 1 (`TestCompareOperators`, `TestAssignOperators`), including collection operators on `List`.
- [ ] **Step 2:** `go test ./internal/flow/value -count=1` fails.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** Passes.
- [ ] **Step 5:** Commit `flow: values and operators`.

### Task 3: Checker — resources and logic elements

**Files:**
- Create: `internal/flow/graph.go` (types), `internal/flow/compile.go`, `internal/flow/compile_logic.go`, `internal/flow/compile_test.go`, fixtures under `internal/flow/testdata/run/`
- Modify: `internal/flow/check.go` (`Check` calls `Compile(nil, content)`), `internal/flow/registry.go` (unchanged API)

**Interfaces:**
- Consumes: Task 2 `value.Type`, operators.
- Produces:
  - `func Compile(snap *metadata.Snapshot, content []byte) (*Graph, Report)`; `snap == nil` skips catalog checks (deploy-time and dry-run callers keep `Check(content)`).
  - `type Graph struct { ProcessType, TriggerType, RunInMode, APIVersion string; Start string; Resources map[string]*Resource; Nodes map[string]*Node; Inputs, Outputs []string }` (Inputs/Outputs sorted by name).
  - `type Resource struct { Name string; Kind ResourceKind; Type value.Type; Input, Output bool; Default *Operand; Formula *FormulaRef; Template []Part }` with `ResourceKind` `Variable`, `Constant`, `Formula`, `TextTemplate`.
  - `type Node struct { Name, Kind string; Next, Fault string; Assign []AssignItem; Rules []Rule; DefaultNext string; Loop *Loop; Record *RecordOp }`.
  - `type Operand struct{ Literal *value.Value; Ref string }` (Ref is a resource name, `name.Field`, or `$Flow.X`).
  - Reason code `CodeUnsupportedOption = "unsupported-option"`.
- Rules (from the design's "What carries over from Plan 20" and D67-04): strict XML (unknown element under a supported kind → `unsupported-option`); every reference and connector resolved, reachable or not; types checked where known; `start` with any trigger or schedule child → `runtime-missing` on `processType`; `$Flow` refs limited to `CurrentDate`, `CurrentDateTime`, `FaultMessage`, `InterviewGuid`, `InterviewStartTime`.
- [ ] **Step 1: Write the failing tests** (no database, `snap == nil` except where noted):
  - `TestCompileProbeFlow`: `compat/fixtures/plan-67/.../P67_Probe.flow-meta.xml` with its record elements stripped (fixture `testdata/run/probe-logic.flow`) compiles; `Inputs` equals the declared `isInput` variables in name order; `Start` = `Dispatch`.
  - `TestRefusesUnknownOption`: an `<assignments>` with `<foo/>` → reason `{assignments, <name>, unsupported-option, "foo isn't supported in flows yet"}`.
  - `TestRefusesDanglingConnectorUnreachable`: an unreachable decision targeting a missing node → `invalid-reference` reason naming it (new code `CodeInvalidReference = "invalid-reference"`).
  - `TestRefusesTriggerOperators`: a condition with `IsChanged` → `unsupported-option`.
  - `TestRefusesRelationshipMerge`: `{!acct.Owner.Name}` in a text template → `unsupported-option` (G67-08).
  - `TestCheckKeepsPlan66Shape`: `Check` on Plan 66's `record_triggered.flow` still reports `runtime-missing` on `processType`.
- [ ] **Step 2:** `go test ./internal/flow -run 'Compile|Refuses|CheckKeeps' -count=1` fails.
- [ ] **Step 3:** Implement. Formulas and templates are parsed into `FormulaRef`/`Part` here but compiled by Task 5's API (until then, `FormulaRef` holds the source and declared type).
- [ ] **Step 4:** Passes; `go test ./internal/flow ./internal/metadeploy ./internal/dryrun -count=1` unchanged.
- [ ] **Step 5:** Commit `flow: checker for resources and logic elements`.

### Task 4: Checker — record elements, catalog, activation

**Files:**
- Create: `internal/flow/compile_records.go`, `internal/flow/compile_records_test.go`, `internal/flow/active.go`
- Modify: `internal/flow/activate.go`

**Interfaces:**
- Consumes: Task 3 `Graph`, `Node`, `Compile`.
- Produces:
  - `type RecordOp struct { Op string /* lookup|create|update|delete */; Object string; Filters []Filter; FilterLogic string; Sort *Sort; First bool; Fields []string; Input string; Assignments []FieldAssign; Output string; OutputAuto bool; OutputAssignments []FieldAssign; NullIfNone bool; IDTo string }`.
  - `func Active(ctx context.Context, tx pgx.Tx, apiName string) (Version, bool, error)`: the active version, false when none.
  - `func ListActive(ctx context.Context, tx pgx.Tx) ([]Definition, error)`: active definitions whose active version is `AutoLaunchedFlow` with no trigger, ordered by API name.
  - `Activate` loads the tenant catalog and calls `Compile(&snap, content)`.
- [ ] **Step 1: Write the failing tests** (database):
  - `TestCompileRecordElementsAgainstCatalog`: the full `P67_Probe` compiles against a seeded tenant (`Account.Name`, `Description`).
  - `TestRefusesMissingField`: a filter on `Account.NoSuch__c` → `invalid-reference` naming `Account.NoSuch__c`.
  - `TestRefusesUnsupportedLookupOption`: each option the Task 1 table refuses → `unsupported-option`.
  - `TestActivateUsesCatalog`: activating a version with a missing field returns the report and leaves `active_version` unchanged.
  - `TestActiveAndListActive`: two flows, one active autolaunched, one inactive → `ListActive` returns one; `Active` returns its version.
- [ ] **Step 2:** Fails. **Step 3:** Implement. **Step 4:** Passes with `go test ./internal/flow ./internal/metadeploy -count=1`.
- [ ] **Step 5:** Commit `flow: record elements, catalog checks, active versions`.

### Task 5: Formulas with flow merge fields

**Files:**
- Create: `internal/formula/params.go`, `internal/formula/params_test.go`
- Modify: `internal/formula/lexer.go`, `parser.go`, `check.go`, `types.go`, `emit.go` (only what merge fields need)

**Interfaces:**
- Produces:
  - `const ContextFlow Context` (new value).
  - `Options.Params map[string]Type`: lower-cased merge names (`inn`, `acct.name`, `$flow.currentdate`) and their types. In `ContextFlow`, `{!name}` and `{!rec.Field}` resolve only through `Params`; plain identifiers are an error.
  - `func EvalParams(ctx context.Context, q Querier, c *Checked, env Env, rows []map[string]any) ([]Result, error)`: one SQL statement for all rows; each row maps the same lower-cased names to values (`string`, decimal string, `bool`, `time.Time`, nil).
  - `type Checked` gains nothing exported beyond what `EvalParams` needs.
- Coordinate: Plan 64 (dneidig) changes the `$` global path in the same parser; keep `$Flow.` handling in `params.go` and don't change `parser.go`'s global error for other `$` names.
- [ ] **Step 1: Write the failing tests** (database for eval):
  - `TestFlowMergeFieldCompiles`: `{!inN} * 2` with `Params{"inn": TNumber}` compiles to Number.
  - `TestFlowMergeUnknown`: `{!nope}` → problem naming `nope`.
  - `TestEvalParamsBatch`: three rows `inn` = 1.234, 2, nil → 2.468, 4, nil (scale is applied by the caller).
  - `TestFlowDateGlobals`: `{!$Flow.CurrentDate}` evaluates to the `env.Now` date in `env.Zone`.
  - `TestRecordContextUnchanged`: the existing corpus test passes unchanged.
- [ ] **Step 2:** Fails. **Step 3:** Implement. **Step 4:** `go test ./internal/formula -count=1` passes.
- [ ] **Step 5:** Commit `formula: flow merge fields`.

### Task 6: Records: automation outside a save, batch writes, modes, reservations

**Files:**
- Create: `internal/records/automation_batch.go`, `internal/records/automation_batch_test.go`
- Modify: `internal/records/automation.go`, `internal/records/save_context.go`, `internal/policy` (only if the with-sharing mode needs a permission constructor)

**Interfaces:**
- Produces:
  - `const ModeSystemWithSharing SaveMode` (after `ModeSystem`): object and field permissions granted, sharing enforced.
  - `func (t *Tx) Automation(ctx context.Context) (context.Context, *Automation)`: uses the unit in `ctx` or begins one.
  - `func (a *Automation) Reserve(queries, statements, rows int) error`: `*LimitError` with the Plan 65 message if that work would exceed a limit; counts nothing.
  - `func (a *Automation) QueryGroup(ctx context.Context, mode SaveMode, texts []string) ([]soql.Result, error)`: one counted query, rows of all results counted.
  - `type BatchRow struct{ ID string; Data map[string]any }`; `type BatchResult struct{ ID string; Err error }`.
  - `func (a *Automation) SaveBatch(ctx context.Context, mode SaveMode, object string, rows []BatchRow) ([]BatchResult, error)`: one statement, `len(rows)` rows; each row in its own savepoint through the same save order as `Save`; a row error goes in its result; a `*LimitError` or other unit-fatal error is the second return.
  - `func (a *Automation) DeleteBatch(ctx context.Context, mode SaveMode, object string, ids []string) ([]BatchResult, error)`.
  - `func (t *Tx) Retry(ctx context.Context, n int, run func(ctx context.Context, tx *Tx, failed map[int]error) error) (map[int]error, error)`: `RetryChunk` for a bound `Tx`.
- [ ] **Step 1: Write the failing tests** (database):
  - `TestSaveBatchCountsOneStatement`: 3 rows → statements +1, rows +3.
  - `TestSaveBatchRowFailureKeepsOthers`: second row with a 300-character Name → its result `STRING_TOO_LONG`, rows 1 and 3 stored.
  - `TestQueryGroupCountsOneQuery`: 5 texts → queries +1.
  - `TestReserveDoesNotCount`: at 100 queries, `Reserve(1,0,0)` returns `Too many SOQL queries: 101` and the counter stays 100.
  - `TestSystemWithSharingSeesOnlySharedRecords` and `TestSystemWithSharingWritesFieldWithoutFLS` (Plan 34 fixtures: a private Account owned by another user; a field the caller can't edit).
  - `TestTxAutomationOutsideSave`: `Tx.Automation` on a fresh context counts against a new unit.
- [ ] **Step 2:** Fails. **Step 3:** Implement. **Step 4:** `go test ./internal/records -count=1` passes.
- [ ] **Step 5:** Commit `records: batch automation writes, reservations, system with sharing`.

### Task 7: Executor core

**Files:**
- Create: `internal/flow/run/run.go` (entry, results), `interview.go` (state, globals, guards), `logic.go` (assignments, decisions, loops), `expr.go` (operands, formulas, templates), `register.go` (`init` registers `AutoLaunchedFlow` and the supported element kinds), tests beside them

**Interfaces:**
- Consumes: Tasks 2–6.
- Produces:
  - `type Result struct{ OK bool; Outputs map[string]any; Errors []Error }`; `type Error struct{ StatusCode, Message string }`.
  - `func Run(ctx context.Context, tx *records.Tx, g *flow.Graph, inputs []map[string]json.RawMessage, now time.Time) ([]Result, error)`: one result per input, in order; the error return is for infrastructure failures only.
  - `var maxSteps = 1_000_000`; `var maxInterviewBytes = 215 << 20` (vars so tests can lower them).
  - scheduler contract for Task 8: `type group struct{ node *flow.Node; members []*interview }`; `func (r *runner) step() ([]group, bool)` advances every interview to its next record node or end and returns groups keyed by node name, ordered by first member index.
- Globals: `InterviewGuid` and `InterviewStartTime` fixed per interview at the start of the call; `CurrentDateTime`/`CurrentDate` = `now` for the whole call (kept across Task 8's replays).
- [ ] **Step 1: Write the failing tests** (database for formula eval):
  - `TestBasicModeMatchesObservation`: `probe-logic.flow`, inputs of observation 3 → outputs equal observation 3's (`outSum` 3.73, 4.5, 5.5; `outText` `Hello Ann, n=1.23`, …; `outIsNull` true/false/false; `outEqualsEmpty` false/true/false; `outNullAdd` 1; `outTextAdd` `x`; `outFormula` 2.47, 4, 6).
  - `TestScaleAppliesOnShowAndOutput` (Review Focus 5).
  - `TestInputErrorsPerInterview`: observation 14's five cases, each with its message; good inputs beside them succeed.
  - `TestLoopOverCollection`: a loop over a 3-item Text collection with `iterationOrder` Asc and Desc builds `abc` and `cba`.
  - `TestCustomConditionLogic`: `1 AND (2 OR 3)` table.
  - `TestRunawayLoopStops` (Review Focus 1): every result is the unhandled-limit shape.
  - `TestInterviewSizeGuard`: with `maxInterviewBytes` lowered by the test (make it a package `var`), a loop that AddItems text to a collection fails the call with the unhandled-limit shape.
  - `TestOutputsOnFailure`: a failed interview's `Outputs` = `{"Flow__InterviewStatus":"Error"}`.
- [ ] **Step 2:** `go test ./internal/flow/run -count=1` fails. **Step 3:** Implement. **Step 4:** Passes.
- [ ] **Step 5:** Commit `flow/run: interviews, logic elements, formulas and guards`.

### Task 8: Executor record elements, faults, partial success

**Files:**
- Create: `internal/flow/run/records.go` (group execution per op), `internal/flow/run/faults.go` (fault routing, messages, retry), tests beside them

**Interfaces:**
- Consumes: Task 6's `Automation` API, Task 7's `group`.
- Rules (record decisions D67-06a–c, D67-08a):
  - Before a group runs, `Reserve` its work (lookup: 1 query; filtered update/delete: 1 query + 1 statement + matched rows after the query; create/update/delete by reference: 1 statement + rows). A reservation failure is a fault for every member: fault path with `$Flow.FaultMessage` = the limit message, or unhandled.
  - Any `*LimitError` after reservation, and any guard failure, fails the whole call (Global Constraints wire strings).
  - A row error goes to its interview only: fault path, or the interview fails unhandled.
  - The call runs inside `tx.Retry`: an attempt with an unhandled interview failure rolls back and replays the surviving interviews from their start; after the third attempt the rest fail (G67-06).
- [ ] **Step 1: Write the failing tests** (database; flow `P67_Probe` from the fixtures, activated in the test tenant):
  - `TestQueryLoopBulkified`: `query` 60 × 2 succeeds; 101 × 1 fails the call; `query`+`query2` 60 each fails both with the observation 6 messages.
  - `TestCaughtLimitContinues`: `query2` 101 → success, `outFault` `Too many SOQL queries: 101`, `counter` 100, `P67 After` committed.
  - `TestFilteredUpdateCountsQuery`: `dml` 100 succeeds, 101 fails.
  - `TestUnhandledFailureRollsBackOnlyItsInterview`: observation 11 → CF1 and CF3 exist, CF2 has the `REQUIRED_FIELD_MISSING` result text exactly.
  - `TestGroupedWriteFaultOneInterview` (Review Focus 4): observation 12 → three `P67 First`, three `P67 After`, F1 and F3, `outFault` text exact with the link.
  - `TestTwoThousandInterviewsOneQuery` (Review Focus 3).
  - `TestDeletedFieldFailsAtRun` (Review Focus 2): compile against a catalog, drop the field, run → each interview fails, no panic.
  - `TestRunModes`: the same lookup under each `runInMode` with a user lacking access → user mode sees nothing, with-sharing sees the shared record only, without-sharing sees all.
- [ ] **Step 2:** Fails. **Step 3:** Implement. **Step 4:** `go test ./internal/flow/... -count=1` passes.
- [ ] **Step 5:** Commit `flow/run: record elements, faults and partial success`.

### Task 9: Actions API

**Files:**
- Create: `internal/platform/http_flow_actions.go`, `internal/platform/flow_actions_test.go`
- Modify: `internal/platform/http_actions.go` (route `custom`, `custom/flow`, `custom/flow/{name}`; `GET actions` adds `"custom"`), `api/candidate-openapi.yaml` (the three paths and schemas), the OpenAPI source the `TestCandidateOpenAPIMatchesSource` test compares
- Import `salescompel/internal/flow/run` from platform so its `init` registers the runtime.

**Interfaces:**
- Consumes: Task 4 `Active`, `ListActive`, `Compile`; Task 7 `Run`.
- Produces: `GET /actions/custom` → `{"flow": "/services/data/v65.0/actions/custom/flow"}`; `GET …/flow` → `{"actions":[{label,name,type:"FLOW",url}]}`; `GET …/flow/{name}` → observation 2's describe shape (inputs/outputs from the graph, `type` `STRING`/`DOUBLE`/`BOOLEAN`/`DATE`/`DATETIME`/`SOBJECT`, plus the two `Flow__` outputs); `POST` → Global Constraints result shapes.
- [ ] **Step 1: Write the failing tests:** `TestFlowActionsList`, `TestFlowActionDescribe` (matches observation 2 field by field), `TestFlowActionInvokeStatuses` (200 mixed, 400 all failed, 200 for `[]`, 400 `MISSING_RECORD` for unknown/inactive/record-triggered, 400 for 2001 inputs), `TestFlowActionBadBody` (`BAD_REQUEST` as `emailSimple`).
- [ ] **Step 2:** Fails. **Step 3:** Implement; the invoke runs in one `s.within` transaction with `records.BeginUnit`, loads the active version and compiles it against the current catalog on every call (D67-11; a cache keyed by SHA-256 and catalog is optional). **Step 4:** `go test ./internal/platform -run 'FlowAction|Actions' -count=1` and `go test ./api -count=1` pass.
- [ ] **Step 5:** Commit `platform: flow actions API`.

### Task 10: Acceptance, docs, close-out

**Files:**
- Create: `compat/clients/node/src/candidate-flow-run-steps.ts`
- Modify: `compat/clients/node/src/candidate-flow-steps.ts` (register `flows/run-autolaunched`), `candidate-acceptance-contract.test.ts` (step list), `docs/compat/plan-67-flow-runtime.md` (built decisions, deviations), `docs/compatibility.md` (flows run: what, limits, gaps), `docs/paths/README.md` (Plan 67 status line), `openspec/changes/plan-67-flow-runtime/tasks.md`

- [ ] **Step 1:** Write the step: deploy `compat/fixtures/plan-67` `P67_Probe` to the candidate, activate version 1, invoke `basic` with observation 3's inputs and `createfail` with observation 11's, assert the outputs and Account names; deactivate and delete the flow in cleanup.
- [ ] **Step 2:** `npm --prefix compat/clients/node run check` passes (offline lab check; the step itself runs in CI).
- [ ] **Step 3:** Docs. `docs/compatibility.md` says plainly: active autolaunched flows run through the actions API; record-triggered, screen and scheduled flows don't yet; the gaps G67-01…09.
- [ ] **Step 4:** `gofmt -l . && go vet ./... && sh scripts/check-file-size.sh && sh scripts/check-dco.sh`; commit `docs(plan-67): acceptance step, compatibility and close-out`.
