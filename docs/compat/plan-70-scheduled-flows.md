# Plan 70 — Scheduled paths and schedule-triggered flows

The [design](../superpowers/specs/2026-12-18-plan-70-scheduled-flows-design.md)
says what the runtime does. This record holds what it is based on: the
Salesforce Help pages and the observations made on the reference trial org
on 2026-12-18 (Task 1), and the decisions, gaps and open questions that
follow. The probe flows and scripts are in
[`compat/fixtures/plan-70/`](../../compat/fixtures/plan-70/), and the
requests and responses are in its
[observation log](../../compat/fixtures/plan-70/observation-log.md).

## Sources

All read 2026-12-18.

- **S1:** *Scheduled Paths*,
  <https://help.salesforce.com/s/articleView?id=platform.flow_concepts_trigger_scheduled_path.htm&type=5>.
  Time sources, offsets, batch size (1–200, default 200), the
  entry-condition rule for trigger-time paths, cancellation when an update no
  longer meets the conditions, re-scheduling when the time field changes,
  deactivation and new versions, retries of a failed interview (15, 30, 60,
  120 and 240 minutes later), batching by minute, the running user, and
  `SELF_RESCHEDULING_ASYNC_PATH`.
- **S2:** *Schedule-Triggered Flows*,
  <https://help.salesforce.com/s/articleView?id=platform.flow_concepts_trigger_schedule.htm&type=5>.
- **S3:** *Schedule-Triggered Flow Limits and Considerations*,
  <https://help.salesforce.com/s/articleView?id=platform.flow_considerations_trigger_schedule.htm&type=5>.
  Start time in the org's default time zone, a Once schedule whose time has
  passed doesn't run, query batches of 200 (1–200), the running user.
- **O:** observation on the reference trial org (Professional Edition trial,
  API 66.0, org time zone America/Los_Angeles).

The Metadata API reference for `FlowScheduledPath` and `FlowSchedule` was
not reachable (its old URL redirects to the new site's overview). The
element names and values below come from the probes and from the stored
metadata the Tooling API returns.

## The probes

The five AutoLaunchedFlow definitions that Plans 65–69 hold took new
versions; nothing was deleted. [`scripts/gen_flows.py`](../../compat/fixtures/plan-70/scripts/gen_flows.py)
writes them, [`scripts/probe.sh`](../../compat/fixtures/plan-70/scripts/probe.sh)
runs the activation probes, and [`scripts/tasks.sh`](../../compat/fixtures/plan-70/scripts/tasks.sh)
lists the Tasks the probes made (deleted ones included). One custom field was
added: `Opportunity.P70When__c` (date/time), readable and editable through
permission set `P70_Observation`.

| Definition | Probe label | What it does |
|---|---|---|
| `P65_Obs2_OppStage` | `P70 Paths` | Opportunity after-save, created or updated, only when updated to meet `Name` starts with `P70` and `P68Mode__c = path`. No immediate path. Scheduled paths: `T1` 1 minute after the trigger (a Description containing `fail` creates a Contact without `LastName`, else a Task); `F1` 1 minute after `P70When__c` (a Task); `A1`, the run-asynchronously path (a Task). Each Task's Subject is `P70|<path>|<version mark>|<Id>|<run time>|<Name>|<Description>|<Amount>|<P70When__c>|<$User.Username>`. Versions 9 (mark `v1`) and 10 (mark `v2`). |
| `P65_Obs4_QueryLoop` | `P70 Sched` | Schedule-triggered, Once, start 2026-12-17 `22:08:00.000Z`, Opportunity records whose Name starts with `P70S`: a Task per record. Version 13. |
| `P67_Probe` | `P70 R <variant>` | The activation probes, versions 6–24 ([`results/probes.md`](../../compat/fixtures/plan-70/results/probes.md) lists each variant, its version and the response). |

Every probe flow was deactivated at the end. The `P70`-named records were
left in the org. [`results/tasks.txt`](../../compat/fixtures/plan-70/results/tasks.txt)
holds the final Task list and [`results/timeline.txt`](../../compat/fixtures/plan-70/results/timeline.txt)
the times of the steps.

## Observations

Times are UTC. "Ran" is the Task's CreatedDate.

| # | Observation | Result |
|---|---|---|
| 1a | Activate a trigger-time path on a created-or-updated flow, and on an updated-only flow, without `doesRequireRecordChangedToMeetCriteria`. | 400 `FLOW_EXCEPTION`, "This flow has a scheduled path with a time source based on when a record is created or updated. Configure the flow to run only when a record is updated to meet the condition requirements.", extended code `FLOW_SCHEDULED_PATH_REQUIRES_RECORD_CHANGED_TO_MEET_CRITERIA`. |
| 1b | The same with a field-time path; a trigger-time path on a created-only flow with no conditions; an updated-only flow with the flag. | All activate. |
| 1c | Offset units. | `Minutes`, `Hours`, `Days`, `Weeks` and `Months` activate (`Minutes` also on the Date field `CloseDate`). `Years` and `Bogus` fail to deploy: "'Years' is not a valid value for the enum 'FlowScheduledPathOffsetUnit'". |
| 1d | Offsets. | `offsetNumber` is signed: -1 (before) activates on both a field-time and a trigger-time path; 0 and 1,000,000 Minutes activate. No bound was found. |
| 1e | A field-time path on `Name`. | Deploy fails: "P1 (Scheduled Path) - The scheduled path has an invalid time source. The Opportunity field "Name" is an unsupported system field, or it’s not a date or date/time field." |
| 1f | `maxBatchSize` 201, 0 and 50. | 201 and 0: 400 "P1 (Scheduled Path) - Enter a batch size between 1 and 200." 50 activates. |
| 1g | A path element that reads `$Record__Prior.Name`. | 400 "PTask (Create Records) - Only flow paths that run immediately can reference the prior values of the triggering record. Remove the $Record__Prior reference from the "PTask" Create Records element." |
| 1h | A scheduled path on a before-save flow; two `AsyncAfterCommit` paths; a delete trigger. | Deploy fails: "Flows with the trigger type RecordBeforeSave can't have scheduled paths."; "You can have only one FlowScheduledPath of pathType AsyncAfterCommit in a flow."; "The Delete record trigger type isn’t compatible with the RecordAfterSave flow trigger type." |
| 1i | A flow with scheduled paths and no immediate path (no start connector). | Activates (`P70 Paths`). |
| 1j | Schedule frequencies and options. | Once, Daily and Weekly activate, with an object and filters and without an object. Monthly and Hourly: 400 "When the TriggerType field is set to "Scheduled", the Frequency field can't be set to "Monthly"." A schedule with `filterFormula` `BEGINS({!$Record.Name}, 'P70R')`: 400 "The formula expression is invalid." (`FORMULA_EXPRESSION_INVALID`); the same formula activates on a record-triggered flow. |
| 2a | Create `P70 O2a` at 05:59:47 with `P70When__c` 06:02:47. | `A1` ran 05:59:49. `T1` (due 06:00:47) ran 06:01:47. `F1` (due 06:03:47) ran 06:03:55. |
| 2b | Seven records created 05:59:47–06:00:21, `T1` due 06:00:47–06:01:21. | All seven `T1` ran together at 06:01:47–06:01:49. |
| 2c | Create `P70 Past` at 06:12:32 with `P70When__c` ten minutes earlier. | `F1` ran 06:13:01, `T1` 06:14:01. An overdue time runs at once. |
| 2d | Running user. | Every path Task was created by the admin who saved the record, and `$User.Username` was the admin. |
| 3a | Create `P70 O3retime` with `P70When__c` +20 minutes, then PATCH it to +5 minutes. | `F1` ran once, at the new time (06:05:52); nothing at the old time (06:20:49). The PATCH didn't run the flow (`A1` once), yet it re-timed the path. |
| 3b | Create `P70 O3cancel`, then PATCH `P68Mode__c` to `x`. | No `T1`, no `F1`. |
| 3c | Create `P70 O3still`, then PATCH `Amount` 5. | One `A1`, one `T1`, one `F1`; `T1`'s Subject shows Amount 5. `$Record` is read when the path runs. |
| 3d | Create `P70 O3delete2` and delete it at once. | No `T1`, no `F1`. (The first delete attempt, `O3delete`, never reached the org; the log has no response for it.) |
| 3e | Create `P70 O3empty` without `P70When__c`. | `A1` and `T1` only. |
| 3f | After `F1` of `P70 O2a` ran, PATCH `P70When__c` to +2 minutes. | `F1` ran again (06:16:02). |
| 5a | Create `P70 V1` (`T1` due 06:08:18, `F1` due 06:15:15), then activate version 10 (mark `v2`) at 06:07:40. | `T1` ran 06:09:02 and `F1` 06:16:02, both with mark `v2`. Pending paths run under the version active when they run. |
| 5b | Create `P70 X1` (`T1` due 06:19:31, `F1` due 06:21:26), then deactivate the flow at 06:18:40. | Neither ran (checked 06:22:55). |
| 6a | Collections create of `P70 B1`, `B2` (Description `fail`), `B3`, `allOrNone` false. | All three saved. `T1` ran for `B1` and `B3`; `B2`'s interview failed (FlowInterview `Error` 06:01:50) and failed again at 06:17:47, the first retry 15 minutes later. |
| 7 | Once schedule, start date 2026-12-17, start time `22:08:00.000Z`, three `P70S` records. | Three Tasks at 06:08:00 UTC, which is 22:08 in the org's time zone. Created by `autoproc@…` (the Automated Process user), `$User.Username` the same. The Tooling API returns the start time as `22:08:00.000Z`. |

Not observed: governor limits per batch (no probe could reach them without
Apex), and the Setup page *Time-Based Automations* (S1 names it and its
Scheduled Date column).

## Decisions

These change or confirm the design's decisions. Each one overrides the
design where they differ.

- **D70-01a, activation (changes D70-01).**
  - A scheduled path is accepted on a RecordAfterSave start only. Its
    fields: `name`, `label`, `connector`, `offsetNumber` (signed; negative
    means before; no bound), `offsetUnit` (`Minutes`, `Hours`, `Days`,
    `Weeks`, `Months`), `timeSource` (`RecordTriggerEvent` or `RecordField`),
    `recordField`, `maxBatchSize` (1–200, default 200), and `pathType`
    `AsyncAfterCommit` for the run-asynchronously path (1c, 1d, 1f).
    `ScheduledPath` therefore holds a signed `Offset` and no `Before` field,
    and `Unit` includes `Weeks`.
  - Refused, each with the observed message in the reason:
    - a time-source field that isn't a date or date/time field of the
      trigger object: `invalid-reference` (1e);
    - another unit, or a batch size outside 1–200: `unsupported-option`
      (1c, 1f);
    - a trigger-time path unless the flow runs on create only, or has
      `doesRequireRecordChangedToMeetCriteria`: `unsupported-option` (1a,
      1b). Field-time paths are allowed on every-time flows;
    - a `$Record__Prior` reference in an element reachable from a path:
      `invalid-reference` (1g);
    - more than one async path: `unsupported-option` (1h).
  - A flow may have paths and no immediate path (1i).
  - A schedule: `frequency` Once, Daily or Weekly, `startDate`, `startTime`,
    optional `object` and `filters` with `filterLogic`. Other frequencies are
    refused with `unsupported-option` "Only Once, Daily and Weekly schedules
    are supported", and a `filterFormula` on a schedule with
    `unsupported-option` (1j).
- **D70-02a, storage (changes D70-02).** Each item also stores `run_as`, the
  user it runs as (D70-04a). `attempts` counts failed runs for the retries
  in D70-04a. A `schedule` row is due at the first occurrence at or after the
  moment a worker first sees the active version; a Once schedule whose time
  has already passed then gets no row (S3). The build stores no activation
  time, and the worker sees a new version within a turn, so this is the
  activation time to within a poll.
- **D70-03a, scheduling from the save (changes D70-03).**
  - Queue: when the flow's immediate path runs for a record (its entry
    conditions match, with the change rule), one item per path whose time is
    computable, and one `async` item due at the save's `now`. A
    computed time in the past is due at once (2c). An empty time field
    schedules nothing (3e).
  - Every update of a record with pending items of an active flow, whether or
    not the flow runs (3a):
    - if the updated record no longer meets the flow's entry conditions,
      delete the flow's pending items for the record (3b);
    - else, for each field-time path whose field changed: if the new time is
      in the future, re-time the pending item or queue a new one when none is
      pending, even if the path already ran (3a, 3f, S1); if not, delete the
      pending item;
    - otherwise nothing changes (3c).
  - Delete removes the record's pending items (3d).
  - Version changes need no hook. A pending item runs under the definition's
    version that is active when it runs, and is deleted if the definition has
    no active version (5a, 5b, S1). *My call:* an item whose path name the
    active version lacks is deleted as well.
- **D70-04a, running (changes D70-04).**
  - Due path items of one definition and path are batched by the path's
    batch size; `$Record` is the stored record at run time (3c). No separate
    re-check of entry conditions: updates already cancel (3b, S1).
  - Running user: a path item runs as `run_as`, the user whose save queued it
    (2d, S1). A schedule runs as the Automated Process user in Salesforce
    (7); this build has none and uses the version's `deployed_by` (G70-01).
    S1 says an inactive triggering user is replaced by the Default Workflow
    User; this build has no such setting and uses `deployed_by` for an
    inactive or missing `run_as` (G70-02).
  - A faulted interview fails only its item (6a). The item is retried 15, 30,
    60, 120 and 240 minutes after each failure (S1, 6a): it goes back to
    `pending` with that due time, `attempts` + 1 and `last_error` set. After
    the fifth retry fails it stays `failed`. A governor limit fails every item
    of the batch the same way.
  - An async path item that, while it runs, would queue the same async path
    for the same record fails that interview with
    `SELF_RESCHEDULING_ASYNC_PATH` (S1; not observed, G70-04).
- **D70-05a, time (confirms D70-05).** `startTime` is wall-clock time in the
  org's `TimeZoneSidKey`, though written with a `Z` (7). Days, Weeks and
  Months offsets keep the local wall-clock time; Minutes and Hours add
  elapsed time (the design's rule; not observed across a time change).
  Salesforce runs a due path within about a minute of its time, grouping by
  minute (2a, 2b); here a worker runs it at its next poll.

## Built

Activation accepts scheduled paths on after-save flows and schedule-triggered
flows with Once, Daily and Weekly schedules, and refuses the rest as D70-01a
lists. The dry run no longer reports these flows as `flow-inactive`.

A save that enters a flow queues its path items in `sc_flow.scheduled_items`
through the save's own transaction, so a failed save, a rollback or a
partial-success replay leaves none, and a pending item per record and path is
unique. Updates cancel and re-time items as D70-03a says, and a delete
removes the record's pending items.

`serve` starts `--scheduler-workers` workers (default 1, 0 none) on their own
pool. Each turn they keep one schedule row per active Scheduled version, then
claim due items tenant by tenant with `FOR UPDATE SKIP LOCKED` and a
two-minute lease, renewed before each batch. Path items run under the
definition's active version, grouped by definition, path and running user,
in batches of the path's batch size, as the user who queued them (or the
version's deploying user). A schedule runs over its object's matching
records in batches of 200, each batch its own unit, resumes after a crash
from the last committed batch, and then moves to its next occurrence after
now; a Once row is deleted. A version that no longer compiles is skipped,
and its items fail and retry like faults. Faults retry 15, 30, 60, 120 and
240 minutes later and then stay failed; a lease reclaimed more than ten
times fails its item. An infrastructure error releases the items a minute
later and counts a reclaim, so a persistent one fails them with its error. A
panic in a run fails its items like a fault and the worker keeps running. A
schedule whose deploying user is inactive records the error and moves to its
next occurrence, and a failed recurring schedule row moves to its next
occurrence at the next turn, keeping its error.

The flow's Setup page lists its failed items first, then pending and running
ones, and an admin can delete a pending or failed path item. A flow's
schedule row can't be deleted: deactivating the flow removes it.

## Gaps

| Id | Gap |
|---|---|
| G70-01 | Schedule-triggered flows run as the version's deploying user; Salesforce uses the Automated Process user. |
| G70-02 | A path whose triggering user is inactive or gone runs as the version's deploying user; Salesforce uses the Default Workflow User. |
| G70-03 | Governor limits per batch are the synchronous ones `run.Run` applies; Salesforce applies asynchronous limits (S1). Not observed. |
| G70-04 | `SELF_RESCHEDULING_ASYNC_PATH` is built from S1's description; not observed. |
| G70-05 | Paths run at the worker's next poll after their time, not on Salesforce's minute grid, and items due within the same minute but claimed in different turns run in different batches. |
| G70-06 | The daily limit of 250,000 scheduled-path or schedule interviews (S1, S3) isn't enforced. |
| G70-07 | Closed by Plan 71: a failed interview sends an error email and is listed in Setup → Failed flow interviews ([record](plan-71-subflows-actions.md)). |
| G70-08 | Updates never cancel or re-time items of a flow that runs on create only; the flow isn't evaluated on update here. Not observed. |
| G70-09 | When a flow's immediate path changes its own record's time field, the item keeps the time computed before that change: the record's second save skips after-save flows (D69-03a). Not observed. |
| G70-10 | A completed Once schedule is re-created if a worker first sees its version at exactly its start instant. |
| G70-11 | One worker turn claims at most 2,000 due items; the rest wait for the next turn. |
| G70-12 | A schedule run selects its object's matching records in the worker, page by page, in one transaction, and stores the ids with the row; very large objects make it slow. |
| G70-13 | While an async path runs for a batch, a save that would queue the same async path for any record of that batch, not only the interview's own record, fails with `SELF_RESCHEDULING_ASYNC_PATH`. |
| G70-14 | Deleting a record removes its pending items only; its failed items stay on the flow's page until an admin deletes them. |
| G70-15 | Where clocks skip midnight, a path that counts from a Date field can be due at the wrong time: `flow.DueAt` (`internal/flow/timecalc.go`) resolves the skipped midnight wrongly. West of UTC (Santiago, Havana) it gives 23:00 on the day before, also when only the day the offset reaches is affected. In Cairo a path counted from the day of the change runs on the right day at 01:00, not at midnight. Workflow rules' delayed actions don't have this error. |

## Open questions

1. Whether Salesforce re-checks a pending item against the entry conditions
   when the item becomes due (for example with a formula that reads related
   records or `TODAY()`). The probes changed records only through updates,
   which cancel (3b).
2. Whether a change to a path's time field schedules the path for a record
   that matches the conditions but never entered the flow (for example one
   created before the flow was activated). This build does, reading S1's
   "whether or not currently scheduled" literally.
