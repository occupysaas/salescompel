# Plan 67 — Flow runtime core: design

Issue: [#115](https://github.com/occupysaas/salescompel/issues/115) ·
Brief: [docs/paths/plan-67-flow-runtime.md](../../paths/plan-67-flow-runtime.md) ·
Roadmap §5 item 2 ([#86](https://github.com/occupysaas/salescompel/issues/86)) ·
Builds on: [Plan 65 design](2026-12-15-plan-65-order-of-execution-design.md),
[Plan 66 design](2026-12-14-plan-66-flow-storage-activation-design.md),
[Plan 20 design](2026-11-03-plan-20-flow-execution-feasibility-design.md).

## Intent

Plan 66 stores flow versions and refuses to activate any of them, because
nothing can run a flow. This plan builds the thing that runs one: an
interpreter for autolaunched flows (no trigger), reached through
`POST /services/data/v65.0/actions/custom/flow/{name}`. Plans 68–72 then
call the same interpreter from the save order's flow slots and from screens.

Success: an admin deploys an autolaunched flow that uses the supported
elements, activates it, and an API client invokes it with one or many input
sets and gets the outputs, record changes, errors and limit behavior
Salesforce gives for the same flow.

## Goals

- A flow interpreter in `internal/flow` that reads the stored XML of a flow
  version, checks it completely against the tenant's catalog, and runs it.
- Resources: variables (scalar, record, collection of either), constants,
  formulas (through Plan 60's engine) and text templates; the `$Flow`
  globals listed below.
- Elements: assignments, decisions, loops, Get, Create, Update and Delete
  Records, each with its fault connector where Salesforce allows one.
- Batched interviews: several interviews of one flow run together, and record
  elements run once per group of interviews waiting on them (bulkification),
  so Plan 68's 200-record batches reuse this runtime unchanged.
- Record access through `records.Tx`, so every flow write runs the full
  Plan 65 save order (validation rules, roll-ups, master saves) and counts
  against the Plan 65 transaction limits.
- Run modes: user context and system context with and without sharing, as
  the flow's `runInMode` says.
- Fault paths, the unhandled-fault error, and rollback of a failed
  interview's changes while the other interviews of the call keep theirs.
- The actions API: list, describe and invoke active autolaunched flows.
- Activation (Plan 66) accepts a version when the checker accepts it,
  element by element and option by option.
- A compatibility record `docs/compat/plan-67-flow-runtime.md` with
  observations, decisions (D67-), gaps (G67-) and open questions (Q67-).

## Non-goals

- Record-triggered starts (Plans 68, 69), scheduled paths (Plan 70),
  subflows, core actions and flow error emails (Plan 71), screens (Plan 72).
- Apex actions, external services, invocable actions of any kind, waits and
  pauses, collection filter and sort elements, transform elements, custom
  error elements, and `$User`/`$Profile`/`$Organization`/`$Setup` globals in
  flow formulas until Plan 64 builds them (then they come free).
- Running a draft or inactive version through the API. Debug runs belong to
  a later UI plan.
- Any app UI. Flows are deployed and run through the APIs.

## Anti-goals

- A flow that SalesCompel accepts but runs differently from Salesforce
  without the difference being a recorded gap. When in doubt, refuse at
  activation with a reason, never guess at run time.
- An interpreter that a flow can make run forever or exhaust memory.
- A second record write path. Flows write only through `records.Tx`.

## Constraints

- CLEAN_ROOM.md: public documentation and observation of the reference org
  only. Plan 20's design is our own and may be reused freely.
- AGENTS.md: no file over 500 lines, signed commits, focused local tests,
  no timing assertions.
- Migrations take their number at merge. This plan expects none: Plan 66's
  `sc_catalog.flow_versions` already holds the XML.
- The reference trial org (energy-agility-7861) expires 2027-01-03. It has
  Flow and deploys flows as Draft; activation goes through Tooling
  `FlowDefinition` (see the Plan 65 fixtures). No custom objects: fixtures
  use Account, Contact and Opportunity with custom fields.

## Approaches

1. **Interpreter over a checked graph (chosen).** Parse the XML once into an
   immutable, fully checked graph (cached by the version's SHA-256), then
   step interviews through it. Batching is a scheduler concern on top of the
   same element code.
2. Compile each flow to Go closures. Faster per step, but adds a build stage
   per version with no benefit at the sizes flows have, and makes per-element
   bulkification harder to see.
3. Translate flows to Apex. Ruled out: the product has no Apex runtime
   (Plan 19 was a parked experiment).

Within approach 1, the maintainer chose (2026-12-16) to build batched
interviews now rather than one interview at a time, because Plan 68 needs
them and retrofitting batching would rewrite the core.

## What carries over from Plan 20

Plan 20 was designed but never built; nothing is reused as code.

Kept: strict XML reading (unknown elements or options are refused, never
skipped); checking every node, reference and connector, reachable or not,
before any record is touched; iterative execution with a step budget so a
cyclic graph ends predictably; discarding a failed run's changes.

Dropped: the synthetic Account store and host (flows use `records.Tx`), the
`internal/compat` location, the String/Boolean-only value model, and Plan
20's own diagnostic codes (the runtime reports Salesforce's errors).

## Decisions

### D67-01 Package layout

- `internal/flow` (existing): storage and activation stay. Add the checker:
  `Compile(snap *metadata.Snapshot, content []byte) (*Graph, Report)`.
  It imports `metadata` and `formula`, not `records`. `Check` becomes a thin
  wrapper that activation calls with the tenant's catalog, so activation
  refuses a flow whose fields don't exist or whose options aren't supported.
- `internal/flow/run` (new): the executor. Imports `records` and `flow`.
  `records` never imports it; Plans 68 and 69 fill the Plan 65 slots by
  registering a stage from `run`.
- The kind/type registry from Plan 66 stays for `Supports`, and `run`
  registers `AutoLaunchedFlow` with no trigger type plus each element kind.
  The checker adds per-option reasons (code `runtime-missing`, message names
  the option) on top.

### D67-02 Values and types

Flow data types map to Go values the record service already uses: String,
Number and Currency (decimal with the declared scale), Boolean, Date,
DateTime, Picklist and Multipicklist (strings), SObject (a record map with
its object name), and collections of each. Null is distinct from empty
String; how Salesforce compares them in decisions is observed in Task 1.
Variables default as Salesforce documents (Null for scalars, empty for
collections). Input variables are set from the call; output variables are
returned. Type mismatches are caught at check time wherever the types are
known.

### D67-03 Formulas and text templates

Flow formulas and `{!...}` merge fields in text templates and values are
checked and evaluated through Plan 60's engine. The engine gains a
resolver for flow resources: `{!name}`, `{!record.Field}`,
`{!record.Lookup__r.Field}` and `$Flow.*` bind as typed parameters instead
of columns. Relationship paths beyond a record variable's own fields
(`{!acct.Owner.Name}`) are refused at activation (G67-08); a flow reads them
with Get Records instead. Formulas are evaluated per batch of interviews in one statement
where the engine allows it. Coordinates with Plan 64 (claimed by dneidig),
which changes the same parser for `$` globals; whichever lands second
rebases.

`$Flow` globals in scope: `CurrentDate`, `CurrentDateTime`, `FaultMessage`,
`InterviewGuid`, `InterviewStartTime`. `$Flow.CurrentStage` and the other
stage globals are out (stages are a later feature).

### D67-04 Elements and options

| Element | Supported | Refused at activation |
|---|---|---|
| assignments | every `FlowAssignmentOperator` that applies to the target type (Assign, Add, Subtract, AddItem, AddAtStart, RemoveFirst, RemoveAll, RemoveAfterFirst, RemoveBeforeFirst, RemovePosition, RemoveUncommon, AssignCount, as Task 1 confirms the enum) | operators on unsupported types |
| decisions | rules in order, `conditionLogic` and/or/custom (`1 AND (2 OR 3)`), the comparison operators for scalar and record values | `IsChanged`, `WasSet`, `WasSelected`, `WasVisited` (Plans 68, 72) |
| loops | `collectionReference`, `iterationOrder`, `assignNextValueToReference`, next and no-more connectors | nothing else exists |
| recordLookups | filters with filter logic, sort, `getFirstRecordOnly`, queried fields, automatic or reference output, output assignments, `assignNullValuesIfNoRecordsFound`, fault connector | `limit` beyond Salesforce's documented options |
| recordCreates | record or collection `inputReference`, or `inputAssignments` with `assignRecordIdToReference`, fault connector | |
| recordUpdates | `inputReference`, or filters plus `inputAssignments`, fault connector | `filterLogic` options Task 1 shows we can't express |
| recordDeletes | `inputReference`, or filters, fault connector | |
| constants, variables, formulas, textTemplates | as D67-02/03 | `apexClass` types, `objectType` of an object the tenant lacks |

Anything else (actionCalls, subflows, screens, waits, collectionProcessors,
transforms, customErrors, orchestrations, `start` with a trigger or schedule)
is refused with `runtime-missing` naming the element.

### D67-05 Batched interviews and bulkification

A call starts N interviews of one active version. The scheduler runs every
interview until it reaches a record element or finishes. Interviews waiting
at the same record element are grouped and the element runs once for the
group:

- Get Records: one SOQL query counted per group; rows counted per record.
- Create, Update and Delete: one DML statement counted per group; rows
  counted per record; the records go through `records.Tx` as one batch so the
  Plan 65 save order sees them together.

Plan 65's `records.Automation` is the write path. Today it is created only
inside a slot and counts one statement per `Save`, `Delete` or `Query` call.
This plan adds `Tx.Automation(ctx)` for a call that starts outside a save,
and batch calls (`SaveBatch`, `DeleteBatch`) that count one DML statement for
N rows and save each row through the same per-row save order, each row in its
own savepoint as sObject Collections does (`itemInSavepoint`). Get Records for
a group is one counted query; the SQL may be one statement per interview.
Plan 68 needs a batch slot signature too; that change belongs to Plan 68.

Then the group's interviews continue. Interviews at different elements are
grouped separately. Which interviews Salesforce actually groups (same
element only, or also across loop iterations) is observed in Task 1 and
recorded; the scheduler implements what is observed, falling back to "same
element, same step" if the org shows nothing finer.

### D67-06 Limits

A flow call is one transaction (`records.BeginUnit`); every interview in it
counts against the same Plan 65 counters (SOQL 100, DML statements 150, DML
rows 10,000), and saves that flow DML starts count against them too, as in
Salesforce. Task 1 (D67-06a–c in the compatibility record) refined this:
F1's rows-retrieved limit (50,000) applies too, the duplicate-update limit
(12) is a gap (G67-07); a
filtered Update or Delete counts a query; a limit that a flow element itself
would exceed fails that element *before* it runs, as a fault its fault
connector can catch (the org showed this, against the help page); an
unhandled one fails every interview of the call. A limit reached inside a
save that the flow started stays Plan 65's uncatchable error.

Salesforce removed the per-interview limit of 2,000 executed elements
(Spring '23, API 57.0 and later; Task 1 confirms against the documentation).
What stops a runaway Salesforce flow is the CPU-time limit, which Plan 65
recorded as a gap. SalesCompel still needs a guard, so: a per-transaction
budget of 1,000,000 element executions, and a cap on the size of one
interview's variables (215 MB, Salesforce's documented flow heap limit, F2). Both fail
with Salesforce's CPU-time or heap error text and are recorded as gaps
(they stand in for limits we can't measure).

### D67-07 Run modes

`runInMode` absent or `DefaultMode`: user context, which Salesforce
documents for a flow started from the REST API (F3, D67-07a). The modes map onto Plan 65's `records.SaveMode`,
which every flow read and write passes:

- user context: `ModeUser` (object, field and sharing checks as the caller);
- `SystemModeWithoutSharing`: `ModeSystem` (exists; grants ModifyAllData, so
  object, field and sharing checks are all skipped);
- `SystemModeWithSharing`: a new `ModeSystemWithSharing` that skips object
  and field permissions but keeps sharing (Plan 34's sharing is real, so
  this differs from without sharing).

Get Records uses the same mode for its query. The save order's own stages
(validation rules, roll-ups, master saves) run as they do for any save.
Records created in system mode are owned by the running user. Output values
are returned to the caller as the flow assigned them, without filtering by
the caller's field access, as Salesforce does for a flow running in system
context (Task 1 checks with a user lacking field access). The mode is set
only by the flow's metadata, never by a request; `policy.ExecutionContext`
is unchanged.

### D67-08 Faults and rollback

- An element with a fault connector that fails for a non-limit reason sets
  `$Flow.FaultMessage` and follows the fault connector; its own changes are
  not written.
- An unhandled fault fails the interview with Salesforce's error, observed
  in Task 1.
- In a grouped DML, each row saves in its own savepoint. A row that fails
  sends its interview down the fault connector (or fails it when there is
  none); the group's other rows stay saved. The interview's earlier writes
  stay while it carries on down a fault path.
- An interview that fails unhandled must leave no changes. The call runs
  under `records.RetryChunk`: the attempt rolls back and replays every
  surviving interview from its start, as Plan 65 does for Bulk. Each
  interview's `$Flow.InterviewGuid`, `InterviewStartTime` and
  `CurrentDateTime` are fixed once per call and kept across replays, so a
  replay sees the same values. Failures found only at the end of the unit
  (master saves) are handled the same way. After the third attempt the
  remaining interviews fail, matching Plan 65's G65-12; recorded as a gap.
- Task 1 checks all three behaviors with several inputs, including a fault
  connector on a grouped Update.

### D67-09 Actions API

- `GET /actions/custom` adds `flow`.
- `GET /actions/custom/flow` lists active autolaunched flows the user may run.
- `GET /actions/custom/flow/{name}` describes its inputs and outputs.
- `POST /actions/custom/flow/{name}` with `{"inputs":[{...}, ...]}` runs one
  interview per input set and returns one result per input, in order, with
  `isSuccess`, `errors` and `outputValues`, in the shape Task 1 records.
  Input count limits, the error for an inactive or unknown flow, and the
  permission a user needs to run a flow come from Task 1.
- `api/candidate-openapi.yaml` gains these paths.

### D67-10 Task 1 before the plan

The org is connected now, so Task 1 runs before the implementation plan is
written. If an observation contradicts a decision here, the decision is
rewritten as a new D67- entry, this design is updated, and the maintainer
is told before planning continues. If the org can't show something (or
expires), the documentation decides and the point is recorded as a gap.

### D67-11 Catalog changes after activation

Activation checks against the catalog at that time. At run time the version
is checked again against the current catalog (the compiled graph is cached
by SHA-256 plus the catalog's revision). A reference to a field or object
that no longer exists or changed type fails the interview with the error
Salesforce gives for an invalid reference, as Task 1 shows. Refusing to
delete a field an active flow uses, as Salesforce does, is a gap (G67-) for
the metadata plans.

### D67-12 apiVersion

Every stored `apiVersion` runs with current semantics; version-dependent
behavior (such as the executed-element limit before 57.0) is a gap.

### D67-13 Evaluating decisions and assignments

Decision conditions and assignment operators run in Go on one value package
shared by the executor. Formulas and text templates go through Plan 60's
engine, evaluated once per element for a whole group of interviews (one
statement, not one per interview). Executor tests cross-check Null, blank
and decimal-scale behavior of conditions against the engine on the same
inputs, so the two can't drift unnoticed.

## Task 1: observation (done 2026-12-16)

Results, sources and the decisions they changed are in
[docs/compat/plan-67-flow-runtime.md](../../compat/plan-67-flow-runtime.md).
The list below is what was asked.

On the reference trial org, using fixtures under `compat/fixtures/plan-67/`:

1. REST invocation shape: list, describe, invoke with 1 and several inputs;
   input count limit; errors for unknown, inactive and record-triggered
   flows; result order.
2. Bulkification: a Get Records and an Update inside a loop and outside,
   invoked with several inputs; read `/limits`-style counters through a
   validation-rule-free probe (e.g. the Plan 65 query-loop fixture pattern)
   to see which elements share one query or statement.
3. Faults: unhandled DML error with several inputs (which interviews keep
   their changes); fault connector on a grouped Update (do the other rows
   save, does the faulted interview keep earlier writes) and
   `$Flow.FaultMessage` text; limit error inside a fault-connected element.
4. Null handling in decisions and assignments (Null vs empty String, Number
   operators on Null).
5. Default run mode for an API-started autolaunched flow, by running as a
   user without field access.
6. Invalid reference at run time: the error when an active flow's field is
   removed or the delete is refused.
7. Documentation read in the browser: Flow limits ("Per-transaction flow
   limits", executed-element limit), `FlowAssignmentOperator` and
   `FlowComparisonOperator` enums, Invocable Actions REST resource.

Each result goes in the compatibility record with its source; anything the
org can't show is a gap or an open question, not a guess.

## Testing

- `internal/flow`: checker unit tests over XML fixtures (every refused
  element and option, every reference error, reachable or not).
- `internal/flow/run`: executor tests with a database, one per element and
  option, plus batching (counts of queries and statements per group),
  limits, run modes, faults and partial rollback.
- `internal/platform`: actions API tests for list, describe, invoke.
- Acceptance: a candidate contract step that deploys, activates and invokes a
  flow over the API, next to Plan 66's flow steps.

## Left to the builder

- Internal names and file split inside `internal/flow` and
  `internal/flow/run`.
- How the compiled-graph cache is keyed and bounded (by SHA-256; size cap
  chosen by the builder).
- The exact SQL the formula resolver emits for flow parameters.
