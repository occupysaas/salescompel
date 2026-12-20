# Plan 74 — Process Builder: design

Issue: [#122](https://github.com/occupysaas/salescompel/issues/122).
Brief: [docs/paths/plan-74-process-builder.md](../../paths/plan-74-process-builder.md).
Builds on Plan 65 (save stages), Plans 67 and 69 (flow runtime, after-save
flows), Plan 70 (the scheduler) and Plan 71 (subflows).

## Intent

Process Builder is retired, but older orgs still depend on its processes:
"when a deal closes, update the account", "five days before the close date,
create a task". Today SalesCompel stores them and the dry run calls each
active one a blocker. After this plan such an org can move first and rebuild
its automation in Flow later, or never.

Salesforce stores a process as a flow with `processType` `Workflow`. A process
that other processes launch has `processType` `InvocableProcess`.

## Goals

- Processes fire when Salesforce fires them, on every path that runs the save
  stages: REST, Composite, Collections, Bulk and the app.
- Immediate actions: record creates and updates, launching a flow or an
  invocable process, and the simple email the flow runtime already sends.
- Scheduled actions through Plan 70's scheduler: queued, re-timed and
  cancelled as records change.
- The repeat option ("evaluate a record multiple times in one transaction").
- A process that can't run says why: at deploy, in Setup and in the dry run.

## Non-goals

- Creating or editing processes in the app.
- Processes started by a platform event (`processType` `CustomEvent`).
- Actions the runtime doesn't have: Apex, Chatter posts, submit for approval
  (Plan 75), custom notifications, quick actions, Quip, and email alerts
  (Plan 79, [#141](https://github.com/occupysaas/salescompel/issues/141)).
- Scheduled actions inside an invocable process (2 of 83 in the survey).
- A new Setup list of waiting scheduled actions. (Corrected while planning: a
  flow's page already has a Scheduled work list, so waiting actions show there.)

## Anti-goals

- A process that runs some of its actions while an admin believes all run.
- A scheduled action that fires twice, is lost on a restart, or runs for a
  record Salesforce would have cancelled it for.
- Processes that update each other looping until the save times out.
- A save on an object without active processes getting slower by more than the
  one flow listing it already reads.

## Constraints

- CLEAN_ROOM.md: behavior from documentation and observation. The public files
  in the survey were read for their shape only. Every fixture is our own.
- `internal/records` imports neither `internal/flow` nor `internal/platform`.
- No source file over 500 lines; no test compares elapsed time to a limit;
  workers take an injected clock; migrations take their number at merge.

## Evidence

### Survey

389 distinct public `Workflow` files. 279 use only record changes and launched
flows. 40 are blocked only by an email alert. 103 have scheduled actions, 31
use the repeat option.

Found while planning: 92 of the 279 also read a field of a related record, such
as the account's owner, and 12 read an org-wide value such as `$User` or
`$Label`. The flow runtime refuses both (G67-08), so 182 of the 279 have neither.
Task 10 of the plan adds related-record fields (agreed by the maintainer,
2026-12-19).

Their shape is regular:

- Root `processMetadataValues`: `ObjectType`, `TriggerType` (`onAllChanges` or
  `onCreateOnly`), `ObjectVariable` and `OldObjectVariable` (the names of the
  variables holding the record and its prior values), and, with the repeat
  option, `RecursiveCountVariable`.
- `startElementReference` names the first element. All but one file have no
  `start` element.
- Each rule is a decision. "Only when the record changes to meet the criteria"
  is a second decision on the prior values. "Is changed" is a small decision
  before the rules, whose outcome a later condition names as if it were a
  boolean resource (`isChangedRule_2_...` `EqualTo` true).
- Scheduled actions are `waits`. Each wait has one or more events, and nothing
  follows a wait but its events. At the start, one decision per wait repeats
  the rule's criteria; its default path adds the wait's name to the output
  collection `cancelWaits`.
- An event's connector leads, usually through a decision that the date isn't
  empty, to the actions, then to an assignment that marks the event as done,
  then back to the wait.

### Observed

Trial org, 2026-12-19, API 67.0. Scripts and results:
[`compat/fixtures/plan-74/`](../../../compat/fixtures/plan-74/).

| # | Observation |
|---|---|
| O1 | A process updates its own record by adding 1. Without the repeat option it runs once per save; with it, 6 times (1 + 5). Each repeat sees the new values. |
| O2 | Process A updates the record so that it meets process B. B runs again only with the repeat option. The evaluation that didn't match wasn't counted: B still ran 6 times. |
| O3 | An after-save flow's own update of the record makes no process run again, with or without the repeat option. |
| O4 | Later actions of one run see the record as it was when the run started. |
| O5 | `onCreateOnly` doesn't run on update. |
| O6 | A failing action fails the save: 400 `CANNOT_EXECUTE_FLOW_TRIGGER`, `fields` `[]`, Plan 69's prefix with the process label, then the row message directly. After-save flows return the element's own code instead. A failure in a launched process names the outer process. |
| O7 | Blank number `LessThan` 5: true. Blank `NotEqualTo` x: true. Blank `Contains` or `StartsWith`: false. Text compares without case. All as the runtime does today. |
| O8 | On create `myVariable_old` is null. Reading one of its fields is an unhandled fault. |
| O9 | `ISNEW()`, `ISCHANGED(...)` and `PRIORVALUE(...)` work in formulas over the process's record. |
| O10 | An update filtered by a blank parent Id changes nothing and goes on. |
| S1 | A scheduled action uses the record as stored when it runs. |
| S2 | `onAllChanges`: an edit that leaves the criteria cancels the action. Leaving and meeting them again queues it again. |
| S3 | `onCreateOnly`: leaving the criteria cancels nothing. |
| S4 | Both triggers: changing the date moves the action, later or sooner. A date moved into the past runs at once, as does one already past when queued. |
| S5 | A blank date queues nothing that runs. Setting it later does, though the rule isn't entered again. |
| S6 | Clearing the date cancels the run. A date then set again hadn't run 5 minutes after it was due. |
| S7 | An action that already ran doesn't run again when the date moves. |
| S8 | Deactivating the process leaves waiting actions, and they run. |
| S9 | Deleting the record drops its waiting actions. |
| S10 | A process with waiting actions can't be deleted; once they are gone, it can. |

Documented (S1 of Plan 65): processes run after workflow and escalation rules
and before after-save flows.

## Approaches

- **A. Run the file exactly as written**, waits included, with paused
  interviews like Plan 72's. Most faithful, but a second waiting system beside
  the scheduler, for a retired tool. Rejected.
- **B. Translate each process into a record-triggered flow** with scheduled
  paths. Least new runtime, but O1, O3, O6, S3, S4 and S8 all differ from
  flows, so it would quietly change behavior. Rejected.
- **C. Run the rules and actions as written; give only the waits to the
  scheduler (chosen by the maintainer).** It depends on waits having the
  surveyed shape. Any other shape is refused with a reason.

## Decisions

The maintainer decided the approach, that a process with any action that can't
run stays off entirely, and that invocable processes are included. The others
marked *my call* aren't documented or observed.

### D74-01 What compiles

- The flow compiler accepts `Workflow` and `InvocableProcess`. Their root
  metadata and `startElementReference` become the same graph and trigger that
  record-triggered flows have, plus the repeat option. A `start` element is
  also accepted when it carries nothing but a connector.
- The record variables are found by the names in the metadata, not by the
  usual `myVariable_` names.
- A condition may name a decision's outcome as a boolean: true when that
  outcome was the one taken, false otherwise.
- Refused as `invalid-reference`: a missing or unknown object, start element or
  record variable. Refused as `unsupported-option`: another trigger type, any
  action outside the goals, and any wait outside D74-05. An email alert's
  reason says it needs email templates.
- One refused element refuses the process. It is stored, inactive, with every
  reason, as Plan 66 does for flows.

### D74-02 When a process runs

- In the reserved `processes` stage, for creates, and for updates when the
  trigger type is `onAllChanges`. The paths that skip after-save flows (data
  loads, roll-up saves of a master) skip processes too.
- Several processes on one object run by API name (*my call*: Salesforce
  promises no order). All of them see one copy of the stored record, read
  after the workflow stage (O4; across processes it is *my call*, as in
  G69-07).
- System context, governor limits and counters are those of after-save flows.
- On create the prior record is null and its fields read as null. Salesforce
  fails there (O8). Files written by Process Builder check for null first, so
  only a hand-edited file could tell; recorded as a gap.

### D74-03 Repeats

- A record's later saves in one transaction skip the stage, as now, except
  that a save **made by a process** runs the processes with the repeat option
  (O1 to O3). Saves made by a flow or process that a process launched count as
  made by it (*my call*).
- Each such process runs at most 6 times per record and transaction. Only a
  run that reaches an action or a wait counts (O2).
- Repeats are nested saves, so the save depth of 16 (D65-07) still applies.
  Several processes that keep setting each other off can reach it first, and
  the save then fails with the depth error (*my call*, a gap).
- In a repeat, the prior record is the record before that save (*my call*).
- Other stages on such a save stay as Plan 69 decided.

### D74-04 Actions

- Record creates and updates are the runtime's own.
- `actionCalls` of type `flow` launch an active autolaunched flow without a
  trigger, or an active invocable process on any object, through Plan 71's
  subflow machinery, with its depth and cycle rules. Inputs may be the
  record itself. Plan 71's target checks apply at deploy, activation and in
  the dry run. Only processes may launch invocable processes.
- For a process these checks go further: the target must have an active version
  that the runtime accepts, or get one in the same deploy. This follows from
  the maintainer's rule that a process with an action that can't run stays
  off; otherwise every save that reaches the launch would fail. A deploy
  activates launched flows before the processes that launch them.
- If the target is deactivated later, the launch fails the save (O6) for every
  user. Plan 71's exception that lets an administrator run an inactive
  subflow doesn't apply.
- An invocable process takes `SObject` or `SObjectId` and looks the record up
  itself, with elements the runtime has. It never runs on a save by itself and
  isn't offered by the actions API or the Run flow menu.
- `emailSimple` is Plan 71's Send Email.
- Failures follow O6.

### D74-05 Scheduled actions

- **Accepted shape.** An event is due a whole number of days or hours, also
  negative, from a date or date/time field of the process's record
  (`DateRefAlarmEvent`), or from the time the rule matched (`AlarmEvent` on
  the wait's start-time variable). Its only condition is that it hasn't run.
  Its path ends at the wait or just ends. Anything else is refused, as is a
  wait in an invocable process.
- **Only once per match.** In an `onAllChanges` process every way to a wait
  must pass a decision on the prior record, as Process Builder itself writes
  it (all 58 in the survey). Without it the action's own update could queue
  the action again without end, so the process is refused.
- **What a scheduled path may read:** the record, constants, formulas over
  them, and variables the path itself sets. The prior record, decision
  outcomes from the save and variables set before the wait are gone by then,
  so a reference to them is refused, as Plan 70 does. One of 166 events in the
  survey has one.
- **Queue.** Reaching a wait queues one item per event, in the save's
  transaction. Due times follow D70-05a: days keep the org's wall-clock time,
  hours add elapsed time. A time in the past is due at once.
- **Blank date.** The item is kept without a due time, so that S5 works, and
  never runs until an edit gives it one. Clearing a date does the same. A date
  set again runs; S6 suggests Salesforce may not (*my call*, a gap).
- **Cancel.** At the end of a run on an edit, the record's items of every wait
  named in `cancelWaits` are deleted, before new ones are queued. This gives
  S2 and S3 without a rule of its own. Items an older version queued are
  matched by wait name too (*my call*: an action for a record that no longer
  qualifies is worse than one lost to a renamed wait).
- **Changes during the run** (*my call*). Due times come from the record as
  stored when the run ends. If an action made the same process run again for
  the record, the newer run decides: a wait it cancelled isn't queued by the
  older run, and one it queued isn't replaced.
- **Re-time.** An edit that changes the date moves the record's waiting items
  for both trigger types, including those of a process since deactivated. A
  date moved into the past is due at once (S4). As for flows, a later save in
  the same transaction that skips the stage doesn't re-time (G73-06).
- **Reached again while waiting** (*my call*): the new item replaces the old.
- **Run.** The item runs the event's path under the **version that queued it**,
  active or not (S8), with the record as stored at that moment (S1), as the
  user whose save queued it. The actions and the removal of the item commit
  together. Retries, leases and an unavailable user follow D70-04a.
- While an item runs, a save it causes may queue the same event for the same
  record again only for a future time. If it would be due at once, the item
  fails like Plan 70's self-rescheduling async path (*my call*).
- A record's deletion removes its items, as for flows. A version with waiting
  items can't be deleted, alone or with its process; the error says so (S10).
- The queue gets a new item kind, so that flow paths keep their own rules
  (current version, no run after deactivation).

### D74-06 Deploy, Setup and dry run

- Deploy and activation use Plan 66's one activation path. Retrieve returns
  the stored bytes.
- The Flows page in Setup already lists processes; its type column says
  "Process" and "Process (launched by another process)" in all five languages.
- The dry run reports a process that compiles as supported and any other
  active one as `flow-inactive` with its reasons.
- Processes already stored stay inactive until someone activates them.

## Left to the builder

How the two record variables map to the runtime's `$Record` and
`$Record__Prior`; how a save is marked as made by a process across the
`internal/records` boundary; how a waiting item without a due time is stored;
file layout; the wording of reasons.

## Testing

- Compiler: own fixtures for each shape in the survey, and one refusal each.
- Runtime against PostgreSQL: O1 to O10 and S1 to S10 as tests, with their
  numbers. Two workers run an item once; a crash between lease and commit
  loses nothing; one process, 200 rows; an action that moves the record out of
  the criteria, or moves its date, before the wait is reached.
- Every write path: REST, Collections, Composite, Bulk; a data load skips.
- Dry run, Setup API and page. One acceptance step in the Node client and one
  browser journey: deploy a process, activate it, save a record, see the
  result. Both in CI only.
- Locally the compiler is also run over the surveyed files, to report how many
  compile and why the rest don't. Neither files nor names enter the repo.
- `docs/compat/plan-74-process-builder.md` records observations, decisions,
  gaps and tests.
