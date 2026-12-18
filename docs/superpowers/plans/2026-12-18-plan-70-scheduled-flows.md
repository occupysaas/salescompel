# Plan 70 — Scheduled paths and schedule-triggered flows: implementation plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Scheduled paths on after-save flows and schedule-triggered flows (once, daily, weekly) run at their times from a durable, leased scheduler inside `serve`. Pending and failed items show in the app.

**Architecture:**
- **`internal/flow`** compiles each scheduled path into its own graph and accepts the Scheduled start.
- **`internal/records`** gains a scheduled-item writer that works inside the save unit, so rollbacks and replays drop the rows with the save.
- **The after-save slot** queues, re-times and cancels items.
- **A new `internal/flow/schedule` package** holds the time arithmetic and the worker. The worker claims due items tenant by tenant, as the Bulk worker does, and runs them in batches through `run.Run`.
- **`serve`** starts the workers.
- **The Setup flow page** lists pending and failed items.

**Tech Stack:** Go, PostgreSQL 17, pgx v5, Vue 3 (`web/`), the Node acceptance client (`compat/clients/node`). One migration, no new dependency.

**Spec:** [docs/superpowers/specs/2026-12-18-plan-70-scheduled-flows-design.md](../specs/2026-12-18-plan-70-scheduled-flows-design.md) ·
**Record:** `docs/compat/plan-70-scheduled-flows.md` (Task 1) ·
**Issue:** [#118](https://github.com/occupysaas/salescompel/issues/118)

## Global Constraints

- **Task 1 first.** Task 1's decisions (D70-xxa) override the design where they differ, each citing its observation. Task 1 runs before every code task.
- **Plan 69 must merge first.** Plan 70 builds on Plan 69 (PR #160); its code tasks start from `main` after that merge.
- **Downtime (maintainer, 2026-12-18):**
  - overdue path items run when the server returns, each once;
  - a schedule whose time passed runs once, and its next time is the first occurrence after now.
- **Batching (maintainer, 2026-12-18):** due items run in batches of the path's batch size (default 200) through `run.Run`, one save unit per batch, in system context without sharing (D68-06). A fault fails only its item. A governor limit fails the batch.
- **One transaction.** Items are written through the triggering save's unit. A failed save, a rollback or a partial-success replay leaves no item behind and no duplicate.
- **Time.** Schedules and day/month offsets use the org's `TimeZoneSidKey`. Hour and minute offsets add elapsed time. All scheduler code takes an injected clock (`func() time.Time`).
- **Workers** start in `serve` behind `--scheduler-workers` (default 1; 0 disables) with their own pool, claim with `FOR UPDATE SKIP LOCKED` and a lease, and find work tenant by tenant like `internal/bulk/worker.go`.
- **Refusals.** Anything a path or schedule uses that isn't supported is refused at activation with Plan 66's report shape and Plan 67's codes (`unsupported-option`, `runtime-missing`, `invalid-reference`).
- **Package boundaries:**
  - `internal/records` must not import `internal/flow`;
  - `internal/flow/schedule` may import `internal/records` and `internal/flow/run`.
- **Migration number** is taken at merge (CONTRIBUTING.md "Migration numbers"). The table has tenant row-level security like `sc_setup.rollup_jobs`.
- **Running user:** the flow version's `deployed_by` (gap; Salesforce uses the Automated Process user).
- **Repository rules:**
  - no source file over 500 lines (`sh scripts/check-file-size.sh`);
  - no test compares elapsed time to a limit, and no test sleeps until a scheduled time;
  - top-level test names are unique across packages;
  - no `t.Skip` in gated tests;
  - web work follows docs/ui-ux.md.
- **Clean room:** documentation and observation only; never read Salesforce or sf CLI source.
- **Local checks only:**
  - focused `go test` per task, `go vet ./...`, `gofmt -l .`;
  - `sh scripts/check-file-size.sh`, `sh scripts/check-dco.sh <base> HEAD`;
  - web type check and build for Task 8;
  - before pushing, `npm --prefix compat/clients/node run check`.

  Database suites run one at a time.
- **Test database:** container `sc-p70-pg` on 127.0.0.1:55470 (memory "Local test database").
- Every commit `git commit -s` with the session's attribution lines.

## Review Focus

1. **A Collections create of 3 with `allOrNone` false where row 2 fails.** Expect exactly one item each for rows 1 and 3 after the replay, and none for row 2. Pinned by `TestScheduledItemsPartialSuccessNoDuplicates` (Task 4).
2. **Two workers polling the same tenant.** Expect each due item to run once. Pinned by `TestSchedulerTwoWorkersRunOnce` (Task 5).
3. **A daily 09:00 schedule across a daylight-saving change in America/New_York.** Expect 09:00 local on both sides of the change. Pinned by `TestNextOccurrenceDST` (Task 3).
4. **A record deleted (or merged away) before its item is due.** Expect the item to disappear without a failed entry. Pinned by `TestDueItemRecordGone` (Task 5).
5. **The server off for 3 days with a daily schedule and 5 overdue path items.** Expect one schedule run, each path item once, and the next schedule time after now. Pinned by `TestSchedulerCatchUpAfterDowntime` (Task 6).

---

### Task 1: Observation, compat record, OpenSpec change

Done by the controller (browser or headless Chromium for docs, `sf` for the org); no subagent.

**Files:**
- Create:
  - `docs/compat/plan-70-scheduled-flows.md` (layout of `docs/compat/plan-69-after-save-flows.md`);
  - `compat/fixtures/plan-70/`: probe flows as new versions of the five existing definitions, scripts, `observation-log.md`;
  - `openspec/changes/plan-70-scheduled-flows/{proposal.md,design.md,tasks.md,specs/flows/spec.md}`.

**Interfaces:**
- Produces, as D70-xxa decisions, the design's eight observations:
  - path units and bounds, time sources, batch size, the async path, and the entry-condition rule for flows with paths;
  - when a due item runs;
  - re-timing, cancellation and record delete;
  - whether due items re-check entry conditions;
  - what version changes do to pending items;
  - per-batch limits and a faulting interview;
  - a Once schedule's running user and time zone;
  - the Setup pending view.

- [ ] **Step 1:** Read the Help pages for scheduled paths, schedule-triggered flows and their limits; record URLs and access dates.
- [ ] **Step 2:** Deploy probes (offsets of a few minutes) and run the observations, waiting for real due times. Save scripts and compacted responses (no tokens).
- [ ] **Step 3:** Write the record: sources, probes, observations, D70-xxa decisions, gaps G70-01…, open questions.
- [ ] **Step 4:** Write the OpenSpec change, one requirement per design goal, with scenarios named after Tasks 2–9's tests.
- [ ] **Step 5:** Deactivate every probe; commit `docs(plan-70): observation, compatibility record and OpenSpec change`.

### Task 2: Checker — scheduled paths and the Scheduled start

**Files:**
- Create: `internal/flow/compile_schedule.go`, `internal/flow/compile_schedule_test.go`
- Modify: `internal/flow/compile_trigger.go` (lift Plan 69's scheduled-path refusal), `internal/flow/graph.go`, `internal/flow/run/register.go`, `internal/dryrun/flow_test.go` (one test)

**Interfaces:**
- Produces:
  - `type ScheduledPath struct { Name, Label string; Offset int; Unit string /* Minutes|Hours|Days|Months per D70-01a */; Before bool; Source string /* "" = trigger time, else field API name */; Async bool; BatchSize int; Graph *Graph }`;
  - `Trigger.Paths []ScheduledPath`, where each path `Graph` shares the flow's resources and starts at the path's first element;
  - `type Schedule struct { Frequency string /* Once|Daily|Weekly */; StartDate string /* YYYY-MM-DD */; StartTime string /* HH:MM:SS */; Object string; Filters, FilterLogic, FilterFormula as Trigger }` on `Graph.Schedule`;
  - `flow.RegisterType("AutoLaunchedFlow", "Scheduled")`.
- Rules (D70-01, adjusted by Task 1):
  - a time-source field must be a date or datetime on the trigger object, else `invalid-reference`;
  - units and bounds outside D70-01a → `unsupported-option`;
  - other frequencies → `unsupported-option` "Only Once, Daily and Weekly schedules are supported";
  - the entry-condition rule for flows with paths as D70-01a says.

- [ ] **Step 1: Write the failing tests:**
  - `TestScheduledPathsParsed` (trigger-time and field-time paths, before/after, async, batch size);
  - `TestScheduledPathGraphStartsAtPath`;
  - `TestScheduledPathRefusals` (a text field as source, a bad unit, the entry-condition rule);
  - `TestScheduleStartParsed` (Once, Daily, Weekly with object and filters; no object);
  - `TestScheduleRefusals` (Monthly);
  - `TestDryRunScheduledFlowsNotInactive`.
- [ ] **Step 2:** `go test ./internal/flow ./internal/dryrun -run 'Schedul' -count=1` fails.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** Those tests pass, and `go test ./internal/flow/... -count=1` passes. Plan 69's `TestAfterSaveRefusals` scheduled-path case changes to expect acceptance.
- [ ] **Step 5:** Commit `flow: scheduled paths and schedule-triggered start`.

### Task 3: Time arithmetic

**Files:**
- Create: `internal/flow/schedule/timecalc.go`, `internal/flow/schedule/timecalc_test.go`

**Interfaces:**
- Produces:
  - `func DueAt(p flow.ScheduledPath, rec map[string]any, trigger time.Time, loc *time.Location) (time.Time, bool)`: false when the source field is empty;
  - `func NextOccurrence(s flow.Schedule, after time.Time, loc *time.Location) (time.Time, bool)`: the first occurrence strictly after `after`, false when a Once schedule has passed;
  - `func OrgLocation(tz string) *time.Location`: unknown or empty → UTC, as the org settings default.

- [ ] **Step 1: Write the failing tests:**
  - `TestDueAtOffsets` (minutes and hours add elapsed time; days and months keep the local wall-clock time; before and after; a date field at midnight local);
  - `TestDueAtEmptySource`;
  - `TestNextOccurrenceDaily`, `TestNextOccurrenceWeekly`, `TestNextOccurrenceOncePassed`;
  - `TestNextOccurrenceDST` (Review Focus 3: daily 09:00 America/New_York on 2027-03-13 and 2027-03-15 → 09:00 local both days).
- [ ] **Step 2:** Fails. **Step 3:** Implement with `time.Date` in `loc`. **Step 4:** `go test ./internal/flow/schedule -count=1` passes.
- [ ] **Step 5:** Commit `flow/schedule: due times and schedule occurrences`.

### Task 4: Storage and queueing from the save

**Files:**
- Create:
  - migration `internal/migration/migrations/00NN_flow_scheduled_items.sql` (number at merge);
  - `internal/records/scheduled.go`, `internal/records/scheduled_test.go`.
- Modify:
  - `internal/flow/run/aftersave.go` (queue, re-time, cancel after each flow's immediate path);
  - `internal/records` delete path (delete pending items of the deleted ids);
  - tests beside them.

**Interfaces:**
- Produces:
  - **Table** `sc_flow.scheduled_items(tenant_id, id, kind text CHECK (kind IN ('path','async','schedule')), definition_id, version_id, path_name, record_id varchar(18), due_at timestamptz, state text CHECK (state IN ('pending','running','failed')), lease_owner, lease_until, attempts int, last_error, created_at, updated_at)`:
    - row-level security and the records role's SELECT/INSERT/UPDATE/DELETE grants;
    - indexes on (tenant, state, due_at), (tenant, definition_id, record_id) and (tenant, definition_id, state);
    - `done` rows are deleted.
  - In `internal/records`, all in the current unit's transaction:
    - `type ScheduledItem struct { Kind, DefinitionID, VersionID, PathName, RecordID string; DueAt time.Time }`;
    - `func (a *Automation) QueueScheduled(ctx context.Context, items []ScheduledItem) error`;
    - `func (a *Automation) CancelScheduled(ctx context.Context, definitionID, recordID string) error`;
    - `func (a *Automation) RetimeScheduled(ctx context.Context, definitionID, recordID, pathName string, due time.Time) error`.
- Behavior (D70-03, adjusted by Task 1):
  - the after-save slot queues one item per path with a computable time (Task 3's `DueAt`; trigger time = the save's `now`; `loc` from the org); an async path is queued with kind `async`, due at the save's `now`;
  - an update that no longer matches the flow cancels that flow's items for the record;
  - a change to a path's source field re-times the item.

- [ ] **Step 1: Write the failing tests:**
  - `TestQueueScheduledInUnit` (a rolled-back unit leaves no row);
  - `TestAfterSaveQueuesPaths` (trigger-time and field-time paths);
  - `TestAfterSaveCancelsWhenNoLongerMatching`;
  - `TestAfterSaveRetimesOnSourceChange`;
  - `TestDeleteRemovesPendingItems`;
  - `TestScheduledItemsPartialSuccessNoDuplicates` (Review Focus 1).
- [ ] **Step 2:** Fails. **Step 3:** Implement. **Step 4:** `go test -p 1 ./internal/records ./internal/flow/run -count=1` passes.
- [ ] **Step 5:** Commit `records, flow/run: queue scheduled path items with the save`.

### Task 5: Worker — claiming and running path items

**Files:**
- Create:
  - `internal/flow/schedule/worker.go` (claim, lease, reclaim, tenant rotation);
  - `internal/flow/schedule/paths.go` (grouping and batches);
  - `internal/flow/schedule/worker_test.go`.

**Interfaces:**
- Consumes: Task 2's path graphs, Task 4's table, `run.Run(ctx, tx, g, inputs, now)`.
- Produces:
  - `type Worker struct { Pool *pgxpool.Pool; Name string; Lease time.Duration /* default 2m */; Poll time.Duration /* default 1s */; Now func() time.Time }`;
  - `func (w *Worker) RunOnce(ctx context.Context) (bool, error)`: one turn, true when it did work;
  - `func (w *Worker) Run(ctx context.Context) error`;
  - `const MaxReclaims = 10`.
- Behavior (D70-04):
  - claim due `path` and `async` items of one tenant with `SKIP LOCKED`;
  - group them by version and path, and batch them by `BatchSize`;
  - per batch, one save unit with `records.ModeSystem` attributed to the version's `deployed_by`;
  - an item whose record is gone is deleted;
  - an item whose flow version is no longer active runs or is deleted, as D70-03a says (the worker checks at claim time, so deactivation needs no hook);
  - re-check the entry conditions only if D70-04a says so;
  - a faulted interview marks its item `failed` with the error and commits the others;
  - a limit marks the batch `failed`;
  - an infrastructure error releases the leases;
  - an expired lease is reclaimed, and after `MaxReclaims` the item fails.

- [ ] **Step 1: Write the failing tests** (injected clock, no sleeps):
  - `TestSchedulerRunsDuePathItem` (creates the flow's Task);
  - `TestSchedulerSkipsNotDue`;
  - `TestSchedulerBatches` (250 items, batch size 200 → two units);
  - `TestSchedulerItemFaultIsolated`;
  - `TestSchedulerLimitFailsBatch`;
  - `TestSchedulerReclaimsExpiredLease`;
  - `TestSchedulerTwoWorkersRunOnce` (Review Focus 2);
  - `TestDueItemRecordGone` (Review Focus 4);
  - `TestDueItemInactiveVersion`.
- [ ] **Step 2:** Fails. **Step 3:** Implement on the pattern of `internal/bulk/worker.go`. **Step 4:** `go test -p 1 ./internal/flow/schedule -count=1` passes.
- [ ] **Step 5:** Commit `flow/schedule: leased worker for scheduled path items`.

### Task 6: Schedule-triggered flows

**Files:**
- Create: `internal/flow/schedule/scheduled.go`, `internal/flow/schedule/scheduled_test.go`

**Interfaces:**
- Consumes: Task 3's `NextOccurrence`, Task 5's worker turn.
- Behavior (D70-02, D70-04, D70-05):
  - each turn inserts a missing `schedule` row per active Scheduled version (due at its first occurrence at or after activation) and deletes rows of inactive versions;
  - a due row queries the object's matching records and runs them in batches of 200, each batch its own unit (no object → one interview);
  - it then stores `NextOccurrence(s, now)` in the same transaction as the claim's completion, or deletes the row for a passed Once.

- [ ] **Step 1: Write the failing tests:**
  - `TestScheduleRowCreatedOnActivation`;
  - `TestScheduleRunsOverMatchingRecords` (450 matching → three batches);
  - `TestScheduleNoObjectRunsOnce`;
  - `TestScheduleOnceDeletedAfterRun`;
  - `TestScheduleRowRemovedOnDeactivate`;
  - `TestScheduleNewVersionNewRow`;
  - `TestSchedulerCatchUpAfterDowntime` (Review Focus 5).
- [ ] **Step 2:** Fails. **Step 3:** Implement. **Step 4:** `go test -p 1 ./internal/flow/schedule -count=1` passes.
- [ ] **Step 5:** Commit `flow/schedule: schedule-triggered flows`.

### Task 7: `serve` wiring and write paths

**Files:**
- Modify: `cmd/salescompel/serve.go` (flag `--scheduler-workers`, default 1; help text), `internal/platform` (an `OpenSchedulerWorker` beside `OpenBulkWorker`)
- Create: `internal/platform/scheduled_flows_test.go`

- [ ] **Step 1: Write the failing tests:**
  - `TestSchedulerWorkersFlag` (0 starts none; negative is an error);
  - `TestScheduledPathRest` (a REST create queues an item, and a worker turn with the clock advanced creates the Task);
  - `TestScheduledPathCollections`;
  - `TestScheduledPathBulk` (400 rows → 400 items);
  - `TestScheduledPathDataLoadQueuesNothing`, with a REST positive control.
- [ ] **Step 2:** Fails. **Step 3:** Implement; fix what the tests expose in Tasks 4–6's files. **Step 4:** `go test -p 1 ./internal/platform -run 'ScheduledPath|SchedulerWorkers' -count=1` passes.
- [ ] **Step 5:** Commit `platform: scheduler workers in serve`.

### Task 8: Pending and failed items in the app

**Files:**
- Modify: `internal/platform/http_flows.go` (routes), `web/src/setup/FlowDetail.vue`, `web/src/setup/flows-api.ts`
- Create: `internal/platform/http_flows_scheduled_test.go`, a web unit test beside `FlowDetail.vue`

**Interfaces:**
- Produces, both under `serveFlows`'s Modify All Data check:
  - `GET candidate/flows/<api>/scheduled` → `{"items":[{"id","kind","path","recordId","dueAt","state","attempts","error"}]}`, newest due first, at most 200;
  - `DELETE candidate/flows/<api>/scheduled/<id>` → 204.
- UI: a "Scheduled work" section on the flow detail page (table; a delete action with a confirmation per docs/ui-ux.md; empty state "No pending or failed scheduled work").

- [ ] **Step 1: Write the failing tests:**
  - `TestFlowScheduledList`;
  - `TestFlowScheduledDelete`;
  - `TestFlowScheduledNeedsModifyAllData`;
  - the web test renders the rows and the empty state.
- [ ] **Step 2:** Fails. **Step 3:** Implement. **Step 4:** Go tests pass; the web type check and build pass.
- [ ] **Step 5:** Commit `app: pending and failed scheduled flow work`.

### Task 9: Acceptance, docs, close-out

**Files:**
- Create: `compat/clients/node/src/candidate-scheduled-steps.ts`, `compat/fixtures/plan-70/acceptance/P70_Scheduled_Path.flow-meta.xml` (standard fields only; a 1-minute path that creates a Task)
- Modify:
  - `compat/clients/node/src/candidate-flow-steps.ts` (register `flows/scheduled-path` after `flows/after-save`);
  - `compat/clients/node/test/candidate-acceptance-contract.test.ts`;
  - `docs/compat/plan-70-scheduled-flows.md` (Built section, gaps);
  - `docs/compatibility.md`, `docs/compat/plan-69-after-save-flows.md` (scheduled paths now supported);
  - `openspec/changes/plan-70-scheduled-flows/tasks.md`;
  - `docs/paths/README.md` (Plan 70 in review).

- [ ] **Step 1:** Write the acceptance step: deploy and activate the fixture under a run-unique name, create an Opportunity, wait (a generous deadline of 5 minutes, polling every 10 seconds) for the Task, then clean up.
- [ ] **Step 2:** `npm --prefix compat/clients/node run check` passes.
- [ ] **Step 3:** Docs: scheduled paths and schedule-triggered flows run; list the gaps (running user, timing tolerance, anything from Task 1).
- [ ] **Step 4:** Run `gofmt -l . && go vet ./... && sh scripts/check-file-size.sh && sh scripts/check-dco.sh <base> HEAD`; commit `docs(plan-70): acceptance step, compatibility and close-out`.
