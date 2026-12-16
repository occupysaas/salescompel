# Plan 65 — Order of execution: design

Issue: [#113](https://github.com/occupysaas/salescompel/issues/113) ·
Brief: [docs/paths/plan-65-order-of-execution.md](../../paths/plan-65-order-of-execution.md) ·
Roadmap §5 item 2 ([#86](https://github.com/occupysaas/salescompel/issues/86)) ·
Paths design: [2026-12-12-declarative-logic-paths-design.md](2026-12-12-declarative-logic-paths-design.md).

## Intent

Salesforce saves a record in a fixed order: system validation, before-save
flows and triggers, custom validation, duplicate rules, the save, after-save
automation, roll-ups and the parent's own save, sharing, commit, then
post-commit work. Plans 67–77 (Flow, Workflow Rules, approvals, assignment
and duplicate rules) each need a defined place in that order. This plan
builds the order once, as one sequence of named stages in the record service,
so no later plan invents its own.

The plan fills no slot with automation. Its visible changes are three:

1. a roll-up that changes a master record runs the master's save (its
   validation rules today, its automation once later plans fill the slots),
   closing G63-08;
2. per-transaction limits that automation counts against, with Salesforce's
   numbers and errors;
3. a depth limit on saves that automation starts from inside a save.

Everything else is a move of existing code with no behavior change.

## Goals

- One ordered save sequence (`internal/records/pipeline.go`) that every
  create, update and upsert runs through, plus the matching delete and
  undelete sequences, each a readable list of named stages.
- Empty, named slots for every automation step the order defines, which
  Plans 67–77 fill by registering into them.
- The existing per-object hooks (`Hook.Before`, `After`, `BeforeDelete`,
  `AfterDelete`, `PrepareDelete`), field validation, validation rules
  (Plan 62) and roll-ups (Plan 63) placed in their stages.
- The same sequence on every write path: REST sObject, Composite, sObject
  Collections, sObject Tree, Composite Graph and Batch, Bulk API 2.0, the app
  (which uses the same endpoints) and data load (with load mode's skips).
- A transaction context carried through every stage: limit counters, save
  depth, per-record entry counts and the current chunk.
- The master's save after a roll-up change (decision M65-02).
- Limits: SOQL queries 100, DML statements 150, DML rows 10,000 per
  transaction (per 200-row chunk on Bulk and data load), counted only for
  work automation does, with Salesforce's error text.
- Save depth: a save that automation starts from inside a save nests at most
  16 deep.
- A compatibility record `docs/compat/plan-65-order-of-execution.md` with
  decisions (D65-), gaps (G65-), open questions (Q65-) and sources.

## Non-goals

- Any automation that fills a slot (Plans 67–77). Tests fill slots with test
  stages only.
- A CPU-time limit. SalesCompel has no measure of CPU time that is the same
  on every machine, and the repository forbids tests that a slow machine can
  fail (AGENTS.md, "Timing in tests"). Recorded as a gap.
- Batch execution of stages (running a stage over all rows of a chunk at
  once, as Apex triggers do). Stages run per row; the chunk context makes
  batching possible later without changing the order.
- Changing which writes skip validation rules today (lead convert, quote
  sync and mirror, undelete, setup-object writes, hook-made system writes;
  D62-16), except the roll-up master save.
- Escalation rules, entitlement rules and criteria-based sharing evaluation
  as automation. They get slots (sharing keeps its current code) and nothing
  else.

## Anti-goals

- A second write path. Every record write still goes through the record
  service; the sequence replaces the order hidden in `hookedWrite`,
  `insertRecord` and `updateRecordFrom`, it does not sit beside it.
- Counting SalesCompel's own SQL. A limit counts what Salesforce would count
  for the automation (a Get Records element is one SOQL query whatever SQL it
  takes), never the statements the record service issues to do its job.
- A test that depends on timing.
- Order that differs by write path.

## Current state

The order exists today but is spread over three functions
(`internal/records`):

1. `create` / `update` (`write.go`): object and field access, owner,
   blob, load id, `checkUpdate`.
2. `hookedWrite` (`hooks.go`): canonical fields, references, defaults,
   `Validate` (system field validation), the object's `Hook.Before`, the
   locked pre-update row.
3. `insertRecord` / `updateRecordFrom` (`write.go`): record type, references
   again, currency, `Validate` again, owner check, lookups,
   `beginRollupInsert`/`beginRollupUpdate` (locks masters), audit stamps,
   precondition, `enforceWrite` (validation rules, D62-16), auto numbers,
   the `INSERT`/`UPDATE`, roll-up calculation (`w.finish`,
   `finishRollupUpdate`), `syncSearch`.
4. back in `hookedWrite`: the object's `Hook.After`.
5. back in `create` / `update`: `touched`, ownership transfer.

Deletes go through `hookDelete` (`PrepareDelete` or `BeforeDelete` /
`AfterDelete`), `beginRollupDelete` and the cascade in `bin_cascade.go`;
undelete through `undelete*.go`. Collections, Composite and Bulk call the
service once per row; validation rules run once per row (D62-18). Roll-up
masters are written by `calculateMasters` as a direct `UPDATE` that runs no
validation rule (G63-08).

## The order (what Salesforce documents)

Source S1: Apex Developer Guide, "Triggers and Order of Execution". Source S2:
"Execution Governors and Limits". Source S3: Flow help, "Record-Triggered
Flows" (re-run rules). The builder reads them in a browser and records each
statement as `documented`, `observed` (Task 1) or `assumed`, as every plan
does (CLEAN_ROOM.md). The list below is the design's reading; Task 1 confirms
it.

1. Load the original record, or initialize a new one. Load the new values.
   From the API, only foreign keys and restricted picklists are checked here.
2. Before-save record-triggered flows.
3. Before triggers (Apex: not in SalesCompel; slot kept for order only).
4. System validation again (required fields, formats, lengths) and custom
   validation rules.
5. Duplicate rules.
6. Save the record (not committed).
7. After triggers (Apex slot).
8. Assignment rules. 9. Auto-response rules.
10. Workflow rules; a workflow field update saves the record again, running
    before and after update triggers once more (not validation rules,
    duplicate rules or flows).
11. Escalation rules.
12. Processes and the flows they launch.
13. After-save record-triggered flows.
14. Entitlement rules.
15. Roll-up summary calculation on the parent; the parent goes through the
    save procedure. Then the grandparent.
16. Criteria-based sharing evaluation.
17. Commit.
18. Post-commit: email sends, asynchronous paths, queued work.

Deletes: before-delete flows and triggers, the delete, after-delete
triggers and flows, roll-ups on the parent. Undelete: the restore, after
undelete triggers, roll-ups.

## Approaches

**A. One explicit sequence of named stages (chosen).** A save becomes an
ordered list of stages in one file. Each object's existing hooks register
into a stage; `hookedWrite`, `insertRecord` and `updateRecordFrom` become
stages; every write path calls the sequence. The order you read is the order
that runs. Largest refactor of the three; it touches the core write path, so
the existing suites are the safety net.

**B. Keep today's functions, add slot calls where they belong.** Smallest
change, but the order stays spread over three functions and every later plan
has to rediscover it, which is the problem this plan exists to remove.

**C. Batch sequence over chunks of up to 200 rows.** Closest to how Apex
triggers run and how limits apply, but Collections, Bulk and Composite would
all move from per-row writes to batch writes: far larger and riskier. A
passes a chunk context to every row, so stages can be batched later without
changing the order.

The maintainer chose A on 2026-12-15.

## Design

### Stages

`internal/records/pipeline.go` defines the stages as an ordered list. Each
stage has a name (stable, used in tests and the compatibility record), a
function over a per-row save state, and a load behavior (`LoadKeep`,
`LoadSkip`, `LoadDefer`, as `load_mode.go` defines them). Stage names and
order for a create or update:

| # | Stage | Contents (today's code that moves here) | Load |
|---|---|---|---|
| 1 | `access` | `writeAccess`, owner on create, blob, load id, `checkUpdate` | keep |
| 2 | `prepare` | canonical fields, references, record type, defaults, currency, `Validate` (system field validation), owner and lookup checks, the locked pre-update row | keep |
| 3 | `before-save-flows` | slot (Plan 68) | skip |
| 4 | `before-triggers` | slot, empty until Apex | skip |
| 5 | `system-before` | the object's `Hook.Before` | per hook |
| 6 | `validate` | `Validate` again on the merged row, `enforceWrite` (validation rules) | rules per `--validation-rules` |
| 7 | `duplicate-rules` | slot (Plan 77) | skip |
| 8 | `save` | roll-up master locks (`beginRollup*`), audit stamps, precondition, auto numbers, `INSERT` / `UPDATE`, `syncSearch` | keep |
| 9 | `system-after` | the object's `Hook.After` | per hook |
| 10 | `after-triggers` | slot, empty until Apex | skip |
| 11 | `assignment-rules` | slot (Plan 76) | skip |
| 12 | `auto-response-rules` | slot | skip |
| 13 | `workflow-rules` | slot (Plan 73) | skip |
| 14 | `escalation-rules` | slot | skip |
| 15 | `processes` | slot (Plan 74) | skip |
| 16 | `after-save-flows` | slot (Plan 69) | skip |
| 17 | `entitlement-rules` | slot | skip |
| 18 | `rollups` | roll-up calculation (`w.finish`, `masterCurrencyChanged`); the masters whose values changed join the chunk's master queue (below) | defer, as today |
| 19 | `sharing` | `touched`, ownership transfer, sharing recalculation as today | keep |
| 20 | `post-commit` | slot: work queued to run after commit (Plan 70) | skip |

Decision M65-01 (builder confirms in Task 1, recorded as D65-01): the
object's own system logic (`system-before`, today's `Hook.Before`, e.g. an
Opportunity's probability from its stage) runs after the before-save slots,
so a value a before-save flow sets is followed by the derived values that
depend on it. With empty slots this changes nothing. Task 1 observes a
before-save flow that sets `StageName` and checks whether `Probability`
follows; if it does not, `system-before` moves before slot 3 and the record
says so.

Moved order: today the roll-up calculation runs inside `insertRecord` /
`updateRecordFrom`, before `Hook.After`. In the sequence it runs at stage 18,
after `system-after`. The master locks are still taken at stage 8, before
the detail row, so the lock order (Plan 63) does not change. The builder
checks that no `Hook.After` reads a roll-up value of a master the same write
changed; if one does, it is listed and kept correct by a test.

Delete sequence: `access`, `before-delete-flows` (slot), `before-triggers`
(slot), `system-before` (`BeforeDelete` / `PrepareDelete`), `save` (the
delete, roll-up locks, cascade), `system-after` (`AfterDelete`, the
`PrepareDelete` action), `after-triggers` (slot), `after-delete-flows`
(slot), `rollups`, `sharing`, `post-commit` (slot). Rows removed by a cascade
keep today's handling (`cascadeDeletes`) and run no slot (G65, assumed: S1
says cascade-deleted child records do not fire delete triggers).

Undelete sequence: `access`, `save` (today's restore), `system-after`,
`after-triggers` (slot), `after-undelete-flows` (slot), `rollups`, `sharing`.

Slots are registered with `registerSlot(stage, object-or-"*", fn)`; later
plans add their functions. A slot function receives the save state and the
transaction context and may change field values (before-save stages only),
fail the row with an error, or start saves of other records through the
context (below).

### Save state and transaction context

The save state is per row: object, operation, id, the caller's values, the
merged new row, the old row (update and delete), hook-added values, and the
stage mask (which stages this save runs; see re-entry and system writes).

The transaction context (`saveContext`, carried in `ctx`) is per record
transaction:

- limit counters: SOQL queries, query rows (counted, see M65-04), DML
  statements, DML rows;
- the chunk: counters reset at each chunk boundary (Bulk, data load);
- save depth: how deep the current save is nested;
- per-record entry counts: how many times each record id has entered the
  after-save stages in this transaction (for Plan 69's five-re-run rule);
- the master queue: masters whose roll-up values changed in this chunk,
  with each one's roll-up values at the start of the chunk (M65-02);
- the post-commit queue.

There is one per Salesforce transaction (M65-09): each graph of a
Composite Graph request, each subrequest of a Composite Batch request, and
otherwise the whole request (REST, Composite, Collections, Tree). Bulk and
data load have one per job transaction, with a chunk every 200 rows. Where
one Postgres transaction holds several Salesforce transactions (Graph runs
every graph in one request transaction, `composite_graph.go`; Batch every
subrequest, `composite_batch.go`), each gets its own context and its own
savepoint, and an error that fails the unit rolls back that savepoint only.

### Limits

Decision (maintainer, 2026-12-15): limits are enforced for what can be
counted, with Salesforce's numbers.

| Limit | Value | Counted when |
|---|---|---|
| SOQL queries | 100 | a slot function runs a query through the context (one per query the automation issues, e.g. one Get Records element) |
| DML statements | 150 | a slot function starts a save or delete through the context (one per statement, whatever the row count) |
| DML rows | 10,000 | rows in those statements |

- Only work a slot does counts. The caller's own write, the record service's
  SQL, system hooks, roll-up calculation and the master save do not.
- The context offers slot functions `Query`, `Save` and `Delete`, which
  count, then run through the record service and the sequence. Slots never
  write SQL directly; a test enforces it.
- Exceeding a limit fails with a `LimitError` whose message is Salesforce's
  text (`Too many SOQL queries: 101`, `Too many DML statements: 151`,
  `Too many DML rows: 10001`; S2). How the error reaches the wire (code and
  wrapping, e.g. a flow error) is observed in Task 1 where an org allows it
  and is otherwise left to the plan that fills the slot; Plan 65 defines the
  error type and its message.
- A limit error cannot be caught by automation and fails its whole unit:
  the Salesforce transaction (above), or on Bulk and data load the chunk.
  Rows of the unit already saved are rolled back too, also on Collections and
  Composite with `allOrNone=false`, where today each row has its own
  savepoint: the unit's savepoint is rolled back and every row of it reports
  the error (assumed, G65).
- Decision (maintainer): Bulk API 2.0 and data load reset the counters every
  200 rows, as S1 and S2 describe for trigger chunks (assumed until
  observed, G65). REST, Composite, Collections (≤ 200 rows), Tree and Graph
  are one chunk per transaction.
- CPU time: not counted (non-goal); recorded as a gap.

M65-04 (builder's call, recorded): query rows (50,000) are counted and
enforced the same way, since the count is exact.

### Re-entry and save depth

A slot that saves a record (the same one or another) calls
`ctx.Save`, which runs the full sequence for that record at depth + 1.

- Every `ctx.Save`, `ctx.Delete` and `ctx.Query` names its mode (M65-10):
  **user** runs the `access` stage and sharing checks as the running user;
  **system** skips `access` and sharing checks. Validation rules run in both
  modes, as S1 and the Flow help describe for flow DML. There is no default:
  the plan that fills a slot picks the mode per automation, as Salesforce
  documents it (record-triggered flows run in system context, for example).
  A test asserts that a system-mode save still runs validation rules and a
  user-mode save refuses a record the user cannot edit.
- Only saves started through the context add to save depth. Writes the
  record service makes itself (hook-made writes, roll-ups, system writes)
  do not, so today's nested chains (quote sync, line items, opportunity)
  cannot reach the limit.

- Save depth over 16 fails with `maximum trigger depth exceeded` (S2), as a
  `LimitError`; documented for Apex, assumed for flows (G65).
- The per-record entry count is kept for Plan 69, which enforces the
  five-re-run rule for record-triggered flows (S3); Plan 65 only counts.
- A workflow field update's second save (S1 step 10) is expressed as a save
  with a stage mask: `system-before`, `validate` (system validation only),
  `save`, `system-after`, `before-triggers`, `after-triggers`. The mask
  exists and is tested here; Plan 73 uses it.

### The master's save after a roll-up (M65-02)

Decision (maintainer, 2026-12-15): when stage 18 changes a roll-up value on
a master, the master goes through its own save.

- Once per chunk, not per row (maintainer, 2026-12-15), as Salesforce
  recalculates and saves the parent once per DML operation. Stage 18 only
  calculates the value and adds the master to the chunk's master queue.
  Before the chunk ends (before commit on REST, Composite, Collections and
  Tree; at each 200-row boundary on Bulk and data load; at the end of each
  graph or batch subrequest) the queue is drained: each master saves once,
  in lock order, so a rule sees the chunk's final value. A request that moves
  50 from detail A to detail B under one master with `Total__c <= 100`
  passes when the final total is within the rule.
- Only masters whose roll-up values changed between the start and the end of
  the chunk (builder confirms in Task 1: a child update that leaves the
  roll-up unchanged; does the master's rule run?). Recorded as D65.
- `ISCHANGED` and `PRIORVALUE` on the master compare with its value at the
  start of the chunk.
- The master's save runs with the mask `before-save-flows`,
  `before-triggers`, `validate` (validation rules on the master's current
  row, with `ISCHANGED` and `PRIORVALUE` seeing the roll-up's old value),
  `duplicate-rules`, the after-save slots, `rollups` and `sharing`. The
  `rollups` stage is kept so a grandparent can follow once a roll-up may
  summarize another roll-up; today it cannot (G63-04), so no grandparent
  value can change and this plan neither locks nor tests a grandparent. It does not run `access` (the user need not be
  able to edit the master), `prepare` or the master's own `Hook.Before` /
  `Hook.After` (they react to user changes, and none of them reads a roll-up
  value today).
- A failing master rule fails the chunk's detail rows under that master with
  that rule's error (`FIELD_CUSTOM_VALIDATION_EXCEPTION`, the rule's message
  and field): the whole request on REST and on Composite with `allOrNone`;
  on Collections and Bulk every row of the chunk that changed that master
  reports the error and is rolled back (the unit's savepoint, then the other
  rows are saved again; how Salesforce reports it is observed in Task 1). On
  every write path, as documented in H1 of Plan 63. Recorded as a deliberate
  behavior change: a detail write that passes today can fail after this plan
  when a master rule reads a roll-up field. Release notes say so.
- It counts against no limit and adds one to save depth.
- Load mode: roll-ups are deferred today (`RecomputeDerived`); the master's
  save does not run on a load, whatever `--validation-rules` says (builder's
  call, recorded).

### System writes

Writes the record service makes itself (lead convert, quote sync and
mirror, files, setup-object writes, roll-up calculation) keep exactly the
stages they run today: many call `insertRecord` or `updateRecord` directly
and run no object hook, and they skip validation rules as D62-16 lists. Each
kind gets a named stage mask equal to what it runs today, so routing them
through the runner changes nothing; the order test asserts each mask. With empty slots, whether
automation slots fire for them is moot; the record lists, per kind of system
write, what S1 says (for example, lead convert fires triggers on the records
it creates) as an open question for Plans 68–69 (Q65).

### Write paths

The builder lists every path that reaches `create`, `update`, `UpsertBy`,
`Delete`, `Undelete` and the bulk and load writers, and proves each runs the
sequence:

- REST sObject create, update, upsert, delete; undelete;
- Composite (with and without `allOrNone`), sObject Collections, sObject
  Tree, Composite Graph, Composite Batch;
- Bulk API 2.0 ingest (insert, update, upsert, delete, hardDelete);
- the app (same endpoints);
- data load (`internal/load`), with each stage's load behavior;
- system writes (lead convert, quote sync and mirror, files, roll-ups), each
  with its own mask (above), not the full sequence.

### Errors

Slot errors fail the row like a validation rule does today: one error per
row on Collections and Bulk, the whole request on REST and on Composite with
`allOrNone`. Limit and depth errors fail the chunk (above).

## Testing

- **Order test**: a test registers a recording function in every slot and
  every system stage for a test object, runs a create, update, upsert,
  delete and undelete on each write path above, and asserts the recorded
  order equals the stage list. One table, every path.
- **No behavior change**: the existing `internal/records`, `internal/platform`,
  `internal/bulk` and `internal/load` suites pass unchanged, apart from the
  tests G63-08 named, which change to expect the master's rule.
- **Master save**: master rule fails a detail create, update, delete,
  undelete and reparent, on REST, Collections (both `allOrNone` values),
  Composite Graph and Bulk; a request that passes through an in-between
  value out of range passes; the master saves once per chunk; unchanged
  roll-up runs no master rule (per Task 1); load mode skips it.
- **Limits**: a test slot issues 100 then 101 queries, 150 then 151 saves,
  10,000 then 10,001 rows; the 101st fails with the documented text; counters
  reset per 200 rows on Bulk and load; the caller's own write and the master
  save count nothing.
- **Depth**: a slot that saves recursively fails at 17 with the documented
  text, and leaves no row written.
- **Slots write no SQL**: a test that a slot function has no `database`
  handle, only the context.
- No timing assertions (AGENTS.md).
- Acceptance: a Node acceptance step for the master save (deploy a master
  rule on a roll-up field, create a detail that breaks it, expect the rule's
  error), listed in `api/candidate-openapi.yaml` if a new candidate endpoint
  is needed (none is expected).

## Task 1: observation

The reference trial org (energy-agility, expires 2027-01-03) has Flow and
validation rules; its debug log shows the order. Observe, where the org
allows, and record each as `observed`:

1. a before-save flow and a validation rule on the same object: the rule
   sees the flow's value;
2. a before-save flow that sets `StageName`: does `Probability` follow
   (M65-01);
3. a master rule on a roll-up field: does a detail write fail, with which
   error and which record named; does an unchanged roll-up run the rule
   (M65-02); in a Collections request (`allOrNone=false`) of rows under one
   master, which rows report the master's error; does an in-between value
   out of range fail (M65-11);
4. a flow that runs 101 Get Records: the error code, message and wrapping
   on REST and Collections;
5. a flow that updates its own record: how many times it re-runs (S3);
6. Bulk API 2.0 with 400 rows and a flow that queries once per record: do
   counters reset per 200 rows.

Anything the org cannot show stays `documented` or `assumed` and becomes a
gap.

## Constraints

- No source file over 500 lines; `pipeline.go` holds the stage list and
  runner, slot registration and the context live in their own files.
- No migration is expected. If one is needed it takes its number at merge.
- CLEAN_ROOM.md: documentation and the reference org only.
- Every commit signed off.

## Decisions

| Id | Decision | By |
|---|---|---|
| M65-01 | Object system logic runs after before-save slots (confirm in Task 1) | design, to confirm |
| M65-02 | The master goes through its own save after a roll-up change | maintainer |
| M65-03 | Limits enforced: queries, DML statements, DML rows; no CPU time | maintainer |
| M65-04 | Query rows counted and enforced too | builder's call |
| M65-05 | Bulk and load reset limits per 200 rows | maintainer |
| M65-06 | Approach A, stages run per row with a chunk context | maintainer |
| M65-07 | Re-entry runs the full sequence; depth limit 16; entry counts kept for Plan 69 | design |
| M65-08 | Load mode runs no master save | design |
| M65-09 | One context per Salesforce transaction (graph, batch subrequest, else request); a limit error fails the unit | design (builder check) |
| M65-10 | Automation saves name their mode, user or system; rules run in both | design (builder check) |
| M65-11 | The master saves once per chunk, from a queue drained before the chunk ends | maintainer |
| M65-12 | System writes keep their current stages as named masks; only context saves add depth | design (builder check) |

## Left to the builder

- Go type names and file split, within the stage names above.
- How the transaction context is threaded (a `ctx` value is the existing
  pattern: `systemWriteKey`, `withoutRules`).
- The exact list of write-path call sites, and the tests' fixture objects.
- The OpenSpec change `openspec/changes/plan-65-order-of-execution/` and the
  plan document, as the brief says.
