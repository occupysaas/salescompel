# Plan 68 — Before-save record-triggered flows: design

Issue: [#116](https://github.com/occupysaas/salescompel/issues/116).
Brief: [docs/paths/plan-68-before-save-flows.md](../../paths/plan-68-before-save-flows.md).
Builds on Plan 65 (order of execution), Plan 66 (flow storage and activation)
and Plan 67 (flow runtime core).

## Intent

Fast field updates are the record-triggered flows admins write most: a flow
that runs before a record is saved and sets fields on that same record
("when Stage is Closed Won, set Probability to 100"). Salesforce recommends
them over after-save flows and triggers for this job. An org that moves to
SalesCompel with active fast field updates should keep getting the same
stored values, on every write path, without the admin rewriting them.

## Goals

- An active flow with `processType` AutoLaunchedFlow and a start element of
  `triggerType` RecordBeforeSave runs in Plan 65's before-save-flows stage
  for its object, on create, update or both (`recordTriggerType` Create,
  Update, CreateAndUpdate).
- Entry conditions: the start element's `filters` with `filterLogic` (and,
  or, custom logic), and a formula condition (`filterFormula`) when the
  observation shows how it is stored.
- `doesRequireRecordChangedToMeetCriteria`: on update, the flow runs only
  when the prior record did not meet the conditions and the new one does.
- `$Record` (the record being saved, writable) and `$Record__Prior` (the
  record before the update, read-only, null on create) as record
  resources, in formulas, conditions, assignments and Get Records filters.
- Changes the flow makes to `$Record` are written with the save, as Plan
  65's slot `Set` already does, and derived values (formula fields,
  validation, Probability from Stage) follow them (D65-01).
- Several flows on one object run in trigger order, then by API name.
- Every write path that runs the before-save-flows stage: REST, Collections,
  Composite, Tree, Graph, Batch, Bulk, the app, and automation DML that
  re-enters the sequence. The data load and internal writes keep their
  masks and run no flow (D65-12).
- Activation refuses what a before-save flow may not do, and what this
  runtime can't run, with Plan 66's reasons.

## Non-goals

- After-save flows, scheduled paths, before-delete flows (Plans 69, 70,
  and later).
- Subflows, actions and Apex in before-save flows (Plan 71 and later).
- Running a batch's before-save flows together (approach C below).
- Before-save flows on the master save after a roll-up change (D68-08).
- Flow Trigger Explorer, debug runs and flow interview logs.

## Anti-goals

- A bulk write that Salesforce accepts failing here with LIMIT_EXCEEDED
  only because a flow's lookup was counted once per record.
- A before-save flow writing a field the running user can't see, through a
  path that leaks the value back to that user beyond what Salesforce shows.
- Silently ignoring an element or option a before-save flow uses: anything
  unsupported is refused at activation with a reason, never skipped.

## Constraints

- Clean room (CLEAN_ROOM.md): behavior from public documentation and from
  observation of the reference org, never from Salesforce or CLI source.
- No source file over 500 lines; focused local tests; acceptance in CI.
- No wall-clock limits in tests unless `TIMING_TESTS=1`.
- The reference trial org expires 2027-01-03; it allows five flows per
  flow type, and record-triggered flows count as AutoLaunchedFlow. Plans 65
  and 67 left five inactive probe flows there; Task 1 may delete Plan 65's
  (their fixtures are in `compat/fixtures/plan-65/`).

## Approaches

The save sequence (Plan 65, D65-06) runs every stage for one record before
the next record starts. Salesforce runs a batch's before-save flows
together, so a Get Records in a fast field update counts as one query for a
200-record batch.

- **A. One record at a time.** Each record runs its own interview in the
  before-save slot. Smallest, but a bulk write with a lookup reaches the
  100-query automation limit after 100 records.
- **B. One record at a time, counted as a batch (chosen).** Same as A, but
  a Get Records element is charged to the governor once per flow version
  and element in each chunk, as a bulkified interview batch would be. Small,
  and bulk limits match for flows without lookups in loops. The database
  still runs one query per record: a speed cost only (CPU time is
  unmetered, D65-03).
- **C. Whole batch together.** Split the sequence so a chunk's records pass
  the earlier stages one by one, then all before-save flows run in one
  batched interview call, then each record continues. Most faithful, but it
  changes Plan 65's per-record error and retry handling, and turns a short
  plan into a large one.

The maintainer chose B (2026-12-17). Lookups inside loops, where a batch
charges one query per loop pass across interviews, are counted the same
way (once per element per chunk) and logged as a gap if the observation
shows a difference.

## Decisions

### D68-01 Activation

- Register the type pair (AutoLaunchedFlow, RecordBeforeSave) with Plan 67's
  registry, so activation stops refusing it.
- The start element must name an `object` the catalog knows and a
  `recordTriggerType` of Create, Update or CreateAndUpdate. Any other
  start option (scheduled paths, `schedule`, an unknown child) is refused.
- Elements allowed in a before-save flow are those Salesforce allows there;
  Task 1 confirms the list. The working assumption: Assignment, Decision,
  Loop, Get Records, formulas, text templates, variables and constants,
  and Update Records only as "update the triggering record" (an Update
  Records whose input is `$Record`, which is an assignment to the record).
  Create Records, Delete Records, any other Update Records, screens,
  actions and subflows are refused with a reason naming the element.
- An assignment to a `$Record` field that can't be set on this object
  (formula, auto number, system or read-only field, unknown field) is
  refused at activation. `$Record__Prior` can't be assigned.
- Plan 66's activation rules (one active version per flow, catalog check,
  D67-11 catalog changes after activation) apply unchanged.

### D68-02 Finding the flows for a save

- A slot registered for `StageBeforeSaveFlows` on every object (`"*"`)
  finds the object's active before-save flows whose trigger matches the
  operation (create, update).
- The active set is read once per transaction and catalog version, not once
  per record, and compiled graphs are reused (Plan 67 caches graphs by
  version).
- Order: `triggerOrder` ascending, flows without one after those with one,
  then API name (brief). Task 1 checks how the org orders equal trigger
  orders and flows without one; a difference is logged.

### D68-03 Entry conditions

- Filters compare `$Record` fields with values or resources, using Plan
  67's operators and value rules (D67-02a), with the start element's
  `filterLogic`. A formula condition is a Boolean Plan 67 formula over
  `{!$Record.Field}` and `{!$Record__Prior.Field}`.
- "Only when a record is updated to meet the condition": on update, the
  conditions are evaluated against `$Record__Prior` and `$Record`; the flow
  runs only when the prior record fails and the new record passes. On
  create, the flag has no effect.
- A record that doesn't meet the conditions starts no interview and costs
  nothing.
- *My call:* the `IsChanged` operator (which Plan 67 refuses as
  "record-triggered only, Plan 68") and the formula functions `ISCHANGED`,
  `PRIORVALUE` and `ISNEW` are in scope, in entry conditions, decisions and
  formulas of a before-save flow. "Stage is changed" is one of the most
  common conditions; refusing it would refuse many real flows.

### D68-04 `$Record` and `$Record__Prior`

- `$Record` is a record value (Plan 67 `KRecord`) of the triggering object
  holding every field the save has: caller values, defaults (Plan 64) and
  stored values on update. `$Record__Prior` holds the stored record before
  the update, from the slot's old row (`SlotRow.Old`), and is null on
  create.
- After the interview finishes, each `$Record` field whose value differs
  from the value the flow started with is written through `SlotRow.Set`.
  A later flow in the order sees the earlier flow's changes.
- Fields the flow reads but the running user can't see are still read: a
  record-triggered flow runs in system context (D68-06).

### D68-05 Bulk counting (approach B)

- Plan 65's unit counts automation queries per chunk. A Get Records element
  in a before-save flow is charged once per chunk for each flow version and
  element, the first time any record's interview reaches it; later records
  in the same chunk run their query uncharged. The rows it returns still
  count toward the 50,000-row limit (D65-04) for every record, unless Task 1
  shows otherwise.
- Bulk API chunks of 200 rows reset the counters (D65-05), so the charge
  repeats per Bulk chunk, as in Salesforce.
- *My call:* the "already charged" record lives with the unit's counters
  and is cleared whenever they are: each partial-success attempt (D67-09d)
  and each Bulk chunk. Automation DML that re-enters the sequence at a
  greater depth is a separate trigger batch in Salesforce, so the record is
  kept per depth: a re-entered save is charged again once.

### D68-06 Run mode and access

- A record-triggered flow runs in system context without sharing: Get
  Records sees every record of the tenant, and the flow may set any field
  of `$Record` whatever the running user's field access (Salesforce's
  documented default for record-triggered flows). `runInMode` values that
  change this are honored if Plan 67 supports them, else refused.
- A field the flow sets that the running user can't read stays hidden in
  that user's response, as Plan 64's hidden defaults are.
- *My call:* a field the flow sets is automation-supplied, not caller-
  supplied: the user's edit access is not checked for it, so a flow may set
  a field the user can't edit. Task 1 item 5 also covers a field the user
  can't edit.

### D68-07 Faults

- An unhandled fault (a failed Get Records, a formula error, a limit) fails
  the record's save with the error Task 1 observes (expected: a
  FLOW_EXCEPTION or CANNOT_EXECUTE_FLOW_TRIGGER error with the flow's
  label in the message). Partial success and retries follow D65-09 and
  D65-11 as for any other failed record.
- *My call:* limits behave as they already do for Plan 65 slots and Plan 67
  interviews: a limit an element would cross is a fault the flow's fault
  connector may handle (D67-06b); unhandled, it fails the record with
  LIMIT_EXCEEDED, and in a partial-success request only that record fails,
  as observation 4 of Plan 65 showed for an after-save flow. Task 1 item 4
  checks both a fault connector and the other rows' outcome.

### D68-08 Master saves and re-entry

- Plan 65 runs the before-save-flows stage on a master saved after a
  roll-up changes (D65-02), with a read-only row and no write. Plan 68 runs
  no before-save flow on that master save (maintainer, 2026-12-17). Task 1
  observes whether Salesforce runs a master's before-save flows there and
  keeps their changes; if it does, the difference is logged as a gap with a
  follow-up issue, and Plan 65's master save is not changed. Every ordinary
  save of the master runs its flows.
- Automation DML that re-enters the sequence (an after-save flow in Plan 69,
  a workflow field update) runs before-save flows again as any save does,
  within the depth limit (D65-07). A workflow field update's resave
  (`maskWorkflowResave`) runs none, as Salesforce documents.

## Task 1: observation (before the plan's code tasks)

Against the reference org, with probe flows in `compat/fixtures/plan-68/`:

1. Which elements and options Flow Builder and the Metadata API accept in a
   before-save flow (deploy probes of each refused kind and record the
   errors).
2. Filters, custom logic and a formula entry condition, and how each is
   stored; "only when updated to meet the condition" on create and update.
3. Order of two and three flows with equal and missing trigger orders.
4. Bulk: a Collections update of 200 records and a Bulk API 2.0 job of 400
   rows with a before-save flow that does one Get Records, and one that
   does a Get Records inside a loop. Record success or LIMIT_EXCEEDED.
5. A flow that sets a field the running user can't read; the API response
   and a later read.
6. The error a fault in a before-save flow returns over REST and in
   Collections.
7. A roll-up master with a before-save flow: does the roll-up save run it,
   and are its changes stored.

Results go to `docs/compat/plan-68-before-save-flows.md`, as Plan 67's did.
A result that contradicts a decision above changes the decision there,
with the observation cited.

## Testing

- Unit tests in `internal/flow` for activation reasons, ordering and entry
  conditions; database tests in `internal/flow/run` and `internal/records`
  for the slot, `$Record` writes, prior values and bulk counting.
- A platform test per write path family (REST, Collections, Composite,
  Bulk) with a fast field update flow; one with 200 records and a Get
  Records proving the chunk charge.
- An acceptance step in the compat lab that deploys a fast field update
  flow, activates it and checks the stored value.

## Left to the builder

- Where the slot code lives (`internal/flow/run` or a new small package),
  as long as `internal/records` doesn't import `internal/flow`.
- How the active-flow cache is keyed and invalidated, within D68-02.
- The exact shape of the chunk charge record in Plan 65's unit (D68-05).
