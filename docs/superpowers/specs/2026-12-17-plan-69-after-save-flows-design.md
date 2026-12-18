# Plan 69 — After-save record-triggered flows: design

Issue: [#117](https://github.com/occupysaas/salescompel/issues/117).
Brief: [docs/paths/plan-69-after-save-flows.md](../../paths/plan-69-after-save-flows.md).
Builds on Plan 65 (order of execution), Plan 67 (flow runtime core) and
Plan 68 (before-save flows, `$Record`, entry conditions, ordering,
charge-once queries).

## Intent

After-save flows do the follow-up work small orgs automate most: when an
Opportunity closes, create a renewal task; when an Account changes owner,
update its open Cases. They run after the record is stored, can read its
Id and system fields, and create, update or delete other records. An org
that moves here with active after-save flows should get the same records
created and changed, on every write path, without rewriting them.

## Goals

- An active flow with `processType` AutoLaunchedFlow and a start element of
  `triggerType` RecordAfterSave runs in Plan 65's after-save-flows stage
  for its object, on create, update or both (`recordTriggerType` Create,
  Update, CreateAndUpdate).
- Entry conditions, `doesRequireRecordChangedToMeetCriteria`, `IsChanged`,
  `ISCHANGED`, `PRIORVALUE` and `ISNEW` work as in Plan 68 (D68-03a).
- `$Record` holds the stored record, with its Id and system fields;
  `$Record__Prior` holds the record before the update (null on create).
  Both are read-only as variables: changing the triggering record takes an
  Update Records element, as in Salesforce.
- Get Records, Create Records, Update Records and Delete Records run through
  Plan 67's record elements. Their writes go through the full save
  pipeline (Plan 65 re-entry, D65-07), so the records they write run their
  own before-save and after-save flows, rules and roll-ups.
- A record saved again in the same transaction (by a flow updating its own
  record, or another automation) skips the stages from assignment rules
  through roll-ups on that save, including after-save flows, as Salesforce
  documents (S1's steps 9–17; G65-10, G65-11).
- Several after-save flows on one object run in the Plan 68 order
  (D68-02a), each in its own interview.
- An unhandled fault fails the triggering record's save and rolls back what
  its flows wrote, with the error shape Plan 65 observed for after-save
  flows ("We can't save this record because the “<label>” process failed.
  …").
- Every write path that runs the after-save-flows stage: REST, Collections,
  Composite, Tree, Graph, Batch, Bulk, the app, and automation DML that
  re-enters the sequence. Data loads and internal writes keep their masks
  and run no flow (D65-12).
- The dry run stops reporting `flow-inactive` for before-save and
  after-save flows the runtime accepts.

## Non-goals

- Delete-triggered flows (`RecordBeforeDelete`). Salesforce has no
  after-delete flow; the brief's "delete" is the before-delete type, which
  has its own stage and stays for a later plan (maintainer, 2026-12-17).
- Scheduled paths (Plan 70), subflows and actions (Plan 71), screens.
- Running a chunk's after-save flows as one batched call (approach C).
- Running flows on a roll-up master save (D68-08, #156).

## Anti-goals

- A bulk write that Salesforce accepts failing here with LIMIT_EXCEEDED only
  because a flow's record element was charged once per record.
- A flow's related-record writes surviving when the triggering save fails.
- A flow running again, endlessly or once too often, because its own
  Update Records saved the triggering record again.
- Silently skipping an element or option an after-save flow uses: anything
  unsupported is refused at activation with a reason.

## Constraints

- Clean room (CLEAN_ROOM.md): behavior from documentation and observation of
  the reference org, never from Salesforce or CLI source.
- No source file over 500 lines; focused local tests; acceptance in CI. No
  wall-clock limits in tests unless `TIMING_TESTS=1`.
- `internal/records` must not import `internal/flow`.
- The reference trial org expires 2027-01-03 and allows five
  AutoLaunchedFlow flows; all five hold Plan 65–68 probes. New probes go in
  as new versions of those definitions; nothing is deleted.

## Approaches

The save sequence runs every stage for one record before the next starts
(D65-06). Salesforce runs a batch's after-save flows together, so a Create
Records element in a fast-follow flow is one DML statement for 200
records.

- **A. One record at a time.** One interview per record, each element
  charged per record. Smallest, but a 200-row write whose flow creates one
  record each reaches the 150-statement limit at record 151.
- **B. One record at a time, charged as a batch (chosen).** As A, but each
  Get, Create, Update and Delete Records element is charged one query or one
  DML statement per chunk, per save depth, per flow version and element,
  the first time any record's interview reaches it (Plan 68's D68-05,
  extended to DML). Rows still count for every record. Small, and
  consistent with Plan 68. Elements inside loops are under-charged (a gap).
- **C. Whole chunk together.** Hold the chunk's after-save flows until the
  chunk ends and run them as one call of Plan 67's batched runner. Limits
  match exactly, but after-save flows would run after roll-ups and sharing
  instead of before them, and per-record failures would have to feed Plan
  65's partial-success replay. Larger and riskier.

The maintainer chose B and kept delete out (2026-12-17).

## Decisions

### D69-01 Activation

- Register (AutoLaunchedFlow, RecordAfterSave) with Plan 67's registry.
- The start element follows Plan 68's rules (object, `recordTriggerType`
  Create/Update/CreateAndUpdate, filters, formula, change flag, trigger
  order 1–2000). Scheduled paths are refused with `unsupported-option`
  naming Plan 70; `RecordBeforeDelete` stays refused (`runtime-missing`).
- Elements: what Plan 67 runs for autolaunched flows (assignments,
  decisions, loops, Get/Create/Update/Delete Records, formulas, text
  templates, variables, constants), plus Update Records with
  `inputReference` `$Record`. Task 1 confirms what Salesforce refuses after
  save. Screens, subflows, actions, custom errors and waits are refused as
  Plan 67 already refuses them in autolaunched flows.
- Assignments to `$Record` or `$Record__Prior` fields are refused with
  `invalid-reference` unless Task 1 shows Salesforce accepts them; Update
  Records on `$Record` is how a flow changes its own record.

### D69-02 Running the flows

- A slot for `StageAfterSaveFlows` on every object (`"*"`) finds the
  object's active after-save flows (listed once per transaction and
  catalog, as Plan 68's slot does), orders them (D68-02a), checks entry
  conditions against the stored record and the prior one, and runs one
  interview per flow and record through a new `run.RunAfterSave` built on
  the same runner as `RunRecord`.
- `$Record` is the record as stored after the save stage (Id, system
  fields, defaults, before-save flow changes); `$Record__Prior` is the
  stored record before the update (`SlotRow.Old`), null on create.
- Each interview runs in system context without sharing (D68-06). Record
  elements write through `records.Automation` (`SaveBatch`, `DeleteBatch`),
  so their records re-enter the sequence at the next depth.

### D69-03 Re-entry and recursion

- The unit already counts after-save entries per record Id (D65-07,
  `saveContext.entries`). On a record's second or later entry in one
  transaction, every stage from assignment rules through roll-ups
  (assignment, auto-response, workflow, escalation, processes, after-save
  flows, entitlement, roll-ups) is skipped for that save (G65-11). Before-
  save flows, before triggers, validation, duplicate rules, the save and
  after triggers still run. *My call:* Plan 69 applies the whole G65-11
  skip, since Plan 65 assigned it to the plans that let automation save a
  record again; existing stage tests that re-save a record change with it.
  Task 1 checks whether a roll-up parent follows a flow's change to its own
  record's summarized field; if Salesforce updates it, roll-ups stay out of
  the skip and the difference is logged.
- *My call:* the count is per transaction, keyed by record Id, so a create
  followed by an update of the same record is a second entry. It is cleared
  with the unit's limits (each Bulk chunk, each retry attempt restores the
  attempt's starting counts) and kept across Composite subrequests that
  share one transaction (`sharedLimits`), matching how Salesforce scopes a
  transaction.
- Depth: each automation write adds one level; depth 17 fails with Plan
  65's "maximum trigger depth exceeded" error.

### D69-04 Bulk counting (approach B)

- `records.Automation` gains charge-once forms for DML (as Plan 68's
  `QueryGroupOnce` for queries), keyed by depth, flow version and element,
  cleared wherever the unit's counters reset (each chunk, each retry
  attempt, Composite subrequests). Different elements, and the same element
  of different flows, are charged separately; the 150-statement limit
  applies to their sum.
- Rows written and rows retrieved count for every record (D65-04).

### D69-05 Faults

- An unhandled fault fails the triggering record with Plan 68's message
  shape (D68-07a): code `CANNOT_EXECUTE_FLOW_TRIGGER` (limits:
  `LIMIT_EXCEEDED` with the `CANNOT_EXECUTE_FLOW_TRIGGER: <b>Limit
  Exceeded</b>…` detail, as Plan 65's observation 4 recorded for an
  after-save flow). A failed record element's own error (for example a
  required field missing on a Create) is the fault message. Task 1 records
  the exact strings.
- The triggering record's failure rolls back everything its flows wrote,
  at every depth: with `allOrNone` the unit rolls back; with partial
  success Plan 65 rolls back the whole attempt and replays the surviving
  rows (D65-09, D65-11), so a failed row's flow writes never survive. No
  new savepoint work is needed.
- Fault connectors handle element failures and limits as in Plan 67
  (D67-06b).

### D69-06 Dry run

- The dry run reports `flow-inactive` only for flows the runtime would
  refuse: it compiles each active flow version with the checker and the
  target catalog, and reports the checker's reasons for those it refuses.
  Flows it accepts (autolaunched, before-save, after-save) get no
  `flow-inactive` item. Every other flow type (screen, scheduled,
  before-delete, platform event) keeps `flow-inactive`, now with the
  checker's reason.

## Task 1: observation (before the plan's code tasks)

Against the reference org, with probe flows in `compat/fixtures/plan-69/`:

1. Elements and options accepted and refused in an after-save flow;
   assignment to `$Record` fields without an Update Records.
2. `$Record` after save: Id, CreatedDate, LastModifiedDate and before-save
   flow changes visible; `$Record__Prior` on update.
3. A flow that updates its own record with Update Records: do before-save
   flows and validation run again, and does the after-save flow run again
   (re-confirm G65-10)?
4. A flow that creates a related record whose object has its own before-
   and after-save flows: both run; the depth at which a chain fails.
5. Bulk: Collections create of 200 with a flow that creates one related
   record each; Bulk API 2.0 with 400 rows; a Create Records inside a loop.
6. Faults: an unhandled Create Records failure (required field missing)
   over REST and in Collections `allOrNone` false; with a fault connector.
7. Order: two after-save flows with trigger orders; before-save flows run
   before after-save ones.

8. A flow that updates its own record's summarized field (Opportunity
   Amount under an Account roll-up): does the parent's total follow?

Task 1 runs before every code task. Results go to
`docs/compat/plan-69-after-save-flows.md`; a result that contradicts a
decision above changes the decision there, with the observation cited, and
the controller rules on it before the code tasks start.

## Testing

- Unit tests in `internal/flow` for activation reasons.
- Database tests in `internal/flow/run` and `internal/records` for the
  slot, re-entry skipping, charge-once DML and rollback.
- Platform tests per write-path family (REST, Collections, Composite, Bulk)
  with an after-save flow that creates and updates related records; one
  with 200 records proving the chunk charge.
- Dry-run tests for the narrowed `flow-inactive`.
- An acceptance step in the compat lab that deploys an after-save flow,
  activates it and checks the related record it creates.

## Left to the builder

- Where `RunAfterSave` and the slot live in `internal/flow/run`, and how
  they share code with Plan 68's before-save slot.
- The shape of the DML charge-once API in `internal/records`.
- How the dry run reaches the checker without importing what it must not.
