# Plan 70 — Scheduled paths and schedule-triggered flows: design

Issue: [#118](https://github.com/occupysaas/salescompel/issues/118).
Brief: [docs/paths/plan-70-scheduled-flows.md](../../paths/plan-70-scheduled-flows.md).
Builds on Plan 65 (order of execution), Plan 67 (flow runtime and its batched
runner), Plan 68 (entry conditions, ordering) and Plan 69 (after-save flows,
the after-save slot, charge-once DML).

## Intent

Small orgs automate reminders and follow-ups with scheduled paths ("create a
task three days after Close Date", "email the owner an hour after the case
opens"), and nightly or weekly housekeeping with schedule-triggered flows. An
org that moves here with these flows active should get the same work done at
the same times, without rewriting them, and should not lose it when the
server restarts or is down for a while.

## Goals

- **Scheduled paths.** A record-triggered after-save flow's `scheduledPaths`
  activate, and their actions run at the scheduled time:
  - offsets from the trigger time or from a date or date/time field of the
    record, before or after, in the units Salesforce allows (Task 1 lists
    them);
  - the time is recalculated when the record's time field changes;
  - pending actions are cancelled when the record no longer meets the
    flow's entry conditions, as Salesforce documents;
  - the run-asynchronously path (`AsyncAfterCommit`) runs soon after the
    commit, on the same scheduler (*my call*: the same element, and cheap
    once the scheduler exists).
- **Schedule-triggered flows.** A flow with start `triggerType` Scheduled
  runs once, daily or weekly at its start date and time:
  - with an object and filters, one interview per matching record;
  - without an object, one interview.
- **Durable scheduler.** Scheduled work is stored in the database in the same
  transaction as the save that creates it, survives restarts, and is claimed
  by leased workers. Several server processes never run the same item twice.
- **Downtime rule (maintainer, 2026-12-18):**
  - overdue scheduled-path items run late when the server comes back;
  - a schedule-triggered flow that missed one or more occurrences runs once
    for all of them, then resumes its schedule.
- **Visibility.** Admins see pending and failed scheduled work in the app,
  per flow, with the record, the due time and the error, and can delete a
  pending item.
- **Batching (maintainer, 2026-12-18).** Due items run in batches through
  Plan 67's batched runner (`run.Run`). Governor limits apply per batch, as
  Salesforce applies them to a batch of scheduled interviews.
- The dry run stops reporting `flow-inactive` for these flows once the
  checker accepts them (Plan 69's D69-06 does this automatically).

## Non-goals

- Time-dependent Workflow Rule actions. Plan 73 reuses this scheduler.
- Scheduled paths on before-save flows, which Salesforce doesn't allow.
- Platform-event-triggered flows, Apex, and actions Plan 71 hasn't added.
- Exact Salesforce timing. Salesforce documents that scheduled actions run
  "as soon as possible" after their time, in batches, and here the same item
  may run a few seconds or minutes off from Salesforce's run.

## Anti-goals

- Losing scheduled work on a restart, a crash or a failed save, or running it
  twice.
- A save that failed or rolled back (including a partial-success replay)
  leaving scheduled items behind.
- A schedule-triggered flow running each missed occurrence back to back after
  an outage, creating duplicate records.
- A record that no longer meets the conditions still getting its reminder.
- Silently skipping an option a scheduled path or schedule uses: anything
  unsupported is refused at activation with a reason.

## Constraints

- Clean room (CLEAN_ROOM.md): behavior from documentation and observation,
  never from Salesforce or CLI source.
- No source file over 500 lines; focused local tests; acceptance in CI. No
  wall-clock limits in tests unless `TIMING_TESTS=1`, and tests drive the
  scheduler with an injected clock, never by sleeping until a time.
- `internal/records` must not import `internal/flow`.
- A migration for the new table takes its number at merge (CONTRIBUTING.md).
- The reference trial org expires 2027-01-03 and allows five
  AutoLaunchedFlow flows, all holding Plan 65–69 probes. New probes go in as
  new versions of those definitions; nothing is deleted. Observations need
  short offsets and real waiting.

## Approaches

Every approach stores scheduled work in a new table, written in the same
transaction as the save that schedules it.

- **A. Scheduler workers in `serve`, modeled on the Bulk workers (chosen).**
  `serve` already starts Bulk workers by default, on the records role, with
  leases, polling, reclaim after a crash and a separate connection pool.
  Scheduler workers sit beside them with the same pattern, claim due items,
  and run them in batches through the batched runner. A small deployment
  gets scheduled work with nothing extra to run.
- **B. A turn in the metadata worker.** Less code, but that worker is the
  separate `salescompel metadata` command running as the database owner. A
  deployment that doesn't run it silently gets no reminders, and record
  writes would bypass the records role. Rejected.
- **C. Reuse `sc_bulk.jobs`.** That table is shaped around Bulk jobs (CSV,
  job states, results). Rejected.

Inside A, due items could run one record at a time with Plan 69's
charge-once counting, or in batches. The maintainer chose batches
(2026-12-18): they match Salesforce's per-batch limits instead of
approximating them.

## Decisions

### D70-01 Activation

- Plan 69's refusal of `scheduledPaths` is lifted. The checker accepts, per
  path: name, label, offset number and unit, before or after, time source
  (the trigger, or a record field of type date or date/time on the trigger
  object), the async path type, and the path's batch size if the metadata
  carries one. Each path's connector leads to elements Plan 69 allows after
  save.
- Salesforce requires a flow with scheduled paths to run only when a record
  is created, or updated to meet the conditions
  (`doesRequireRecordChangedToMeetCriteria`). Task 1 confirms the exact rule;
  the checker refuses what Salesforce refuses, with Plan 67's codes.
- A schedule-triggered flow: start `triggerType` Scheduled, `schedule` with
  frequency Once, Daily or Weekly, a start date and a start time; optional
  object, filters and filter formula. Other frequencies or options are
  refused with `unsupported-option`.
- `(AutoLaunchedFlow, Scheduled)` is registered with Plan 67's registry.

### D70-02 Storage

- A new table, `sc_flow.scheduled_items` (*my call* on the schema name; the
  builder may place it beside the flow tables instead). One row per pending
  action. The columns are:
  - tenant, id, kind (`path`, `async` or `schedule`);
  - flow definition, version and path name;
  - record id (null for an object-less schedule run);
  - due time;
  - state (`pending`, `running`, `failed`, `done`);
  - lease holder and lease expiry, attempts, last error;
  - created and updated times.
- Row-level security by tenant, like `sc_setup.rollup_jobs`. Indexes:
  - due pending items;
  - pending items per record and flow, for cancellation;
  - failed items per flow, for the app.
- Done rows are deleted, or kept for a short window for the app (*my call*:
  delete on success, keep failed ones until an admin deletes them).
- Schedule-triggered flows keep one `schedule` row per active version with
  the next due time. Running it computes and stores the following
  occurrence in the same transaction.
- **Who writes `schedule` rows** (*my call*, after the builder check). The
  scheduler workers own them, so activation needs no new hook in the
  metadata path. On each turn, a worker lists the tenant's active Scheduled
  versions and inserts a missing row, due at the version's first occurrence
  at or after its activation. A row whose version is no longer active is
  deleted when it is next seen. A new version is a new row computed from its
  own start date, time and frequency, and the old version's row goes away
  with it.

### D70-03 Scheduling from the save

- The after-save slot (Plan 69), after a flow's immediate path runs, queues
  one item per scheduled path whose time is computable. A record field that
  is empty schedules nothing, as Salesforce documents. The rows are written
  through the save's unit, so a failed or rolled-back save (including a
  partial-success attempt that is replayed) leaves none.
- On an update that the flow's entry conditions no longer match, pending
  items of that flow for the record are deleted. On an update that changes
  a path's time field, the item's due time is recalculated. Task 1 observes
  both.
- Deleting a record deletes its pending items. *My call:* paths that bypass
  the normal delete (merge losers, purge, data loads) need no extra
  bookkeeping. The run-time check below skips and deletes an item whose
  record is gone, so no orphan sweep is needed.
- If Task 1 shows Salesforce allows scheduled paths on a flow that runs on
  every matching update (no `doesRequireRecordChangedToMeetCriteria`),
  that mode is supported. "No longer meets" then means the updated record
  fails the conditions, compared on every update of the object. If
  Salesforce refuses that mode, the checker refuses it too.
- Deactivating a flow, or activating another version, leaves pending items
  of the old version to run as Salesforce does, or deletes them. Task 1
  observes which.

### D70-04 Running

- Scheduler workers start in `serve` beside the Bulk workers (a
  `--scheduler-workers` flag, default 1; 0 turns them off). They use their
  own pool, claim due items with `FOR UPDATE SKIP LOCKED` and a lease, and
  reclaim items whose lease expired, failing an item after a bounded number
  of reclaims as the Bulk worker does.
- **Tenants.** Workers find work tenant by tenant, as the Bulk worker does:
  list `public.tenants`, set the tenant context, claim under row-level
  security, and rotate so one tenant can't starve the others. No new
  privileged role or security-definer function.
- **Path entry points** (*my call*). The checker compiles each scheduled path
  into its own graph, whose start connector is the path's first element and
  which shares the flow's resources. `run.Run` keeps its signature.
- **Paths.** Due items are grouped by tenant, flow version and path. Each
  group runs in batches of the path's batch size (default 200; Task 1
  confirms the bound). One save unit and one call of `run.Run` per batch, in
  system context without sharing (D68-06). Each interview gets `$Record` as
  stored at run time and starts at the path's first element.
- **Re-check.** Before running, a path item checks that the record still
  exists (an item whose record is gone is deleted) and, if Salesforce
  re-checks, that it still meets the flow's entry conditions. Task 1
  observes the second.
- **Schedules.** A due schedule row queries the object's records that match
  the filters, then runs them in batches of 200 (*my call*: the documented
  batch size). Each batch is its own unit, so one failing batch doesn't
  undo the others. An object-less schedule runs one interview.
- **Running user.** The work is attributed to the user Salesforce documents
  (Automated Process for paths, and for schedules the user Task 1 finds).
  This build has no such user, so it uses the flow version's deploying user
  (*my call*, logged as a gap).
- **Failures.** An interview's unhandled fault fails that item: it is marked
  `failed` with the error, and the batch's other items still commit, as
  Salesforce reports a failed scheduled interview without undoing the
  others. Task 1 confirms. `run.Run` already does this: its record runner
  rolls back a failed interview's writes and replays the rest (Plan 67).
  A governor limit fails every item of the batch, as `run.Run`'s limit
  handling does. Infrastructure errors release the lease and retry.

### D70-05 Time

- Schedules use the org's default time zone (`TimeZoneSidKey`) for their
  start time and for daily and weekly recurrence, including the
  daylight-saving change. Task 1 confirms against Salesforce.
- Path offsets in days or months are computed in the org's time zone from
  the source value. Hour and minute offsets add elapsed time.
- **Downtime (maintainer):**
  - overdue path items run when the server returns;
  - a schedule row whose time has passed runs once, and its next time is the
    first occurrence after now.
- All scheduling code takes an injected clock, so tests set the time instead
  of waiting.

### D70-06 Visibility

- The flow's page in the app shows pending and failed scheduled items with
  record, path, due time, attempts and error, and lets an admin delete a
  pending or failed item. It follows docs/ui-ux.md.
- *My call:* a read-only REST endpoint under the app's existing flow routes
  backs it. Salesforce exposes these through Setup pages, not a public API,
  so the endpoint is SalesCompel's own.

## Task 1: observation (before the code tasks)

Against the reference org, with probe flows in `compat/fixtures/plan-70/`:

1. **Activation.** Scheduled-path options accepted and refused: units,
   bounds, time sources, the async path, batch size, and the entry-condition
   rule for flows with paths. Schedule frequencies and options.
2. **Timing.** A path with a short offset from the trigger, and one from a
   date/time field. When does it run relative to its time?
3. **Change.** Update the time field before the item runs; update the record
   so it no longer meets the conditions; delete the record.
4. **Re-check.** Does a due item re-check the entry conditions at run time?
5. **Versions.** Deactivate the flow, or activate a new version, with items
   pending.
6. **Batches.** Several records due together: limits per batch, and one
   faulting interview among them.
7. **Schedules.** A Once schedule a few minutes ahead, with an object and
   filters. Which user is recorded as creator of what it writes? Which
   time zone applies?
8. **Pending view.** Whatever Setup shows for pending and failed scheduled
   work, noted only as a guide for the app.

Results go to `docs/compat/plan-70-scheduled-flows.md`. A result that
contradicts a decision above changes the decision there, citing the
observation, and the controller rules on it before the code tasks start.

## Testing

- Checker unit tests for paths and schedules.
- Database tests for queueing from the save, including rollback and partial
  success, cancellation, recalculation and record delete.
- Worker tests with an injected clock:
  - claim, lease and reclaim;
  - two workers never running one item;
  - batches and per-item failure;
  - the downtime rules.
- Platform tests: a REST and a Collections create schedule items; a worker
  turn runs them; a Bulk load of 400 schedules 400 items.
- A web test for the pending and failed list.
- An acceptance step in the compat lab that deploys a flow with a scheduled
  path a minute out and checks its action ran (the candidate's scheduler is
  driven by the real clock there, so the step waits with a generous
  deadline).

## Left to the builder

- The table's exact schema location, and the worker's package
  (`internal/flow/schedule` or beside the Bulk worker).
- How the after-save slot hands items to `internal/records` without
  `internal/records` importing `internal/flow`. A records-level "scheduled
  items" writer keyed by plain strings is the likely shape.
- Batch grouping details, and the reclaim limit.
