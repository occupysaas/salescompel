# Plan 68 — Before-save record-triggered flows

The [design](../superpowers/specs/2026-12-17-plan-68-before-save-flows-design.md)
says what the runtime does. This record holds what it is based on: the
observations made on the reference trial org on 2026-12-17 (Task 1), the
documentation read the same day, and the decisions, gaps and open questions
that follow. The probe flows, fields and scripts are in
[`compat/fixtures/plan-68/`](../../compat/fixtures/plan-68/), and every
request and response is in its
[observation log](../../compat/fixtures/plan-68/observation-log.md)
(200-row bodies shortened to their distinct shapes).

## Sources

- **H1:** Salesforce Help, *Before-Save Record-Triggered Flows*
  (`platform.flow_concepts_trigger_record.htm`), read 2026-12-17.
- **H2:** Salesforce Help, *Define the Run Order of Record-Triggered Flows for
  an Object* (`platform.flow_task_trigger_run_order.htm`), read 2026-12-17.
- **H3:** Salesforce Help, *Decide Between Before-Save and After-Save
  Record-Triggered Flows*
  (`platform.automate_flow_build_get_started_record_triggered_before_or_after_save.htm`),
  read 2026-12-17.
- **H4:** Salesforce Help, *How Entry Conditions Work in Record-Triggered
  Flows* (`platform.automate_flow_build_working_with_conditions_record_triggered_flows.htm`),
  read 2026-12-17.
- **H5:** Salesforce Help, *Working with the Triggering Record in
  Record-Triggered Flows* (`platform.automate_flow_build_triggering_record.htm`),
  read 2026-12-17.
- **O:** observation on the reference trial org (Professional Edition trial,
  API 66.0).

What the pages say, in short: a before-save flow updates the triggering
record through `$Record` with no extra save, and runs immediately before
Apex before triggers (H1). Only Assignment, Decision, Get Records and Loop
are supported (H1, H3). Trigger order values 1–1,000 run first in ascending
order, ties by API name; flows without a value run next "in the order of
their activation dates"; values 1,001–2,000 run last, ascending, ties by API
name (H2). For new records the before state meets no condition (H4). A
deleted custom field that a flow references makes the flow fail with
`UNKNOWN_EXCEPTION: An unexpected error occurred`, but Salesforce's
dependency check prevents deleting a field that any flow version references
(H4).

The Metadata API reference for `FlowStart` was not read: the Chrome
extension was not connected, and the stored shapes below come from what the
org accepted on deploy.

## The probes

The org allows five AutoLaunchedFlow flows and Plans 65 and 67 hold all
five, so the probes went in as new versions of those five definitions;
nothing was deleted. The versions are written by
[`scripts/gen_flows.py`](../../compat/fixtures/plan-68/scripts/gen_flows.py)
and [`scripts/gen_refused.py`](../../compat/fixtures/plan-68/scripts/gen_refused.py).

| Definition | Probe label | What it does |
|---|---|---|
| `P65_Obs1_BeforeSave` | `P68 Z A` (flow A) | Opportunity, Create and Update, `Name` starts with `P68`: appends `A` to `P68Tag__c`. With `P68Mode__c = access` it also sets `P68Hidden__c` (no read access for the user) and `P68ReadOnly__c` (read-only for the user). |
| `P65_Obs2_OppStage` | `P68 B` (flow B) | Same trigger, appends `B`. Modes: `lookup` (one Get Records of Account `P68 Anchor`), `loop` (that Get Records `P65Loops__c` times), `loopfault` (the same with a fault connector that appends `F:` and `$Flow.FaultMessage`), `div` (a formula `1 / P65Loops__c`). |
| `P65_Obs4_QueryLoop` | `P68 C` (flow C) | Same trigger, appends `C`. Its later versions carried the element probes (observation 1). |
| `P65_Obs5_SelfUpdate` | `P68 E` (flow E) | Trigger order 2000, appends `E`; each version has another entry condition (observation 2). |
| `P67_Probe` | `P68 Acct` | Account, Create and Update, `Name` starts with `P68`: sets `Description` to `"flow:" & TEXT(P65Total__c)`. |

Fields `Opportunity.P68Tag__c`, `P68Mode__c`, `P68Hidden__c`,
`P68ReadOnly__c` and permission set `P68_Observation` were deployed and
left in the org. Every probe flow was deactivated at the end.

## Observations

| # | Observation | Result |
|---|---|---|
| 1a | Deploy a before-save flow with each element kind. | Refused at deploy, with these messages: Create Records "A flow can’t include Create Records elements when TriggerType is set to Record—Run Before Save."; Delete Records, Action, Subflow and Screen the same with their names; Update Records with filters on Account "Because this is a Fast Field Updates flow, this element can update only Triggering Account. …"; Update Records with `inputReference` `$Record` and no field "… you must update at least 1 field on Triggering Opportunity."; a scheduled path "Flows with the trigger type RecordBeforeSave can't have scheduled paths."; an assignment to `$Record__Prior.Name` "You can’t assign values to this read-only variable: $Record__Prior." |
| 1b | Elements accepted at deploy. | Custom Error, Loop, Update Records with `inputReference` `$Record` and an `inputAssignments` (stores the value), assignments to `$Record.ExpectedRevenue`, `$Record.Id`, `$Record.NoSuch__c`, and `$Record` = `$Record__Prior`. |
| 1c | Activate and save with each accepted element. | Loop, Update Records of `$Record` and whole-`$Record` assignment: activate, saves succeed. Custom Error: the save fails with 400 `FIELD_CUSTOM_VALIDATION_EXCEPTION`, its message, `fields: []`. `ExpectedRevenue` and `Id`: activation succeeds, the save fails with 400 `INVALID_FIELD_FOR_INSERT_UPDATE` "Invalid target field for field update." and `fields: ["ExpectedRevenue"]` (`["Id"]`). Unknown field: activation fails with 400 `FLOW_EXCEPTION` "X (Assignment) - The element has an invalid reference to "$Record.NoSuch__c"." (`extendedErrorCode` `ELEMENT_INVALID_REFERENCE`, severity `WARNING_BLOCK_ACTIVATION`). |
| 2a | Stored shape of entry conditions. | Start children `filterLogic` (`and`, `or` or custom text such as `1 AND (2 OR 3)`), `filters` (`field` without `$Record.`, `operator`, `value`), `filterFormula` (formula text over `{!$Record.F}`), `doesRequireRecordChangedToMeetCriteria`. `triggerOrder` is a child of `Flow`, not of `start`. `IsChanged` filters take a Boolean value. |
| 2b | AND conditions, no flag: create meeting; create failing; updates that keep meeting, go from failing to meeting. | The flow runs on every create or update after which the record meets the conditions, whether or not it met them before. |
| 2c | The same with `doesRequireRecordChangedToMeetCriteria` true. | Create meeting: runs. Update that keeps meeting (even with a changed Amount): doesn't run. Update from failing to meeting: runs. |
| 2d | Custom logic `1 AND (2 OR 3)` with 3 an `IsChanged` on Amount. | Matches its logic; `IsChanged` is false on create. |
| 2e | `filterFormula` with `ISCHANGED({!$Record.Amount})`, without the flag; a formula without `ISCHANGED` with the flag. | Without the flag: runs whenever the formula is true after the save; `ISCHANGED` is false on create. With the flag: as 2c. |
| 3a | A no order, B order 5, C order 1500. | `BAC`. |
| 3b | A and B no order, B activated before A (A re-activated); C order 5. | `CBA`: flows without an order run by activation date, not API name. |
| 3c | A, B, C all order 5 (A's label `P68 Z A`, activated last). | `ABC`: equal orders run by API name, not label or activation. |
| 4a | Collections update of 200 records: one Get Records each; a Get Records in a 60-pass loop each; 101 passes each. | One lookup: all succeed. 60 passes: all succeed (one query per pass for the whole batch). 101 passes: every row fails with `LIMIT_EXCEEDED` (message in 6a). |
| 4b | Collections, 200 rows, one row with 101 passes, `allOrNone` false and true. | All 200 fail either way: that row `LIMIT_EXCEEDED`, the other 199 `CANNOT_EXECUTE_FLOW_TRIGGER` "We can't save this record because the “P68 B” process failed. Give your Salesforce admin these details. This interview has been terminated as another interview in the same bulk execution request failed with the following error: <b>Limit Exceeded</b>…". |
| 4c | Bulk API 2.0, 400 rows, loops of 60, 150 and 201 passes. | 60 and 150: 0 failed. 201: 400 failed, each `LIMIT_EXCEEDED:` and the 6a message. Bulk chunks allow 200 queries (as Plan 65 observed). |
| 5 | Flow A in mode `access` on create. | 201. The response and a later read show `P68ReadOnly__c = "ro"` and no `P68Hidden__c`; a query naming `P68Hidden__c` fails with `INVALID_FIELD` "No such column". With read access granted for a moment, `P68Hidden__c` reads `hid`. The flow set both fields though the user can't edit one and can't read the other. |
| 6a | Unhandled fault over REST: a 101-pass loop. | 400 `[{"message": "We can't save this record because the “P68 B” process failed. Give your Salesforce admin these details. CANNOT_EXECUTE_FLOW_TRIGGER: <b>Limit Exceeded</b><br>You or your organization has exceeded the maximum limit for this feature. Error ID: <n>-<n> (<n>)", "errorCode": "LIMIT_EXCEEDED", "fields": []}]`. In Collections the same message with `statusCode` `LIMIT_EXCEEDED`. The flow's label appears in curly quotes. |
| 6b | The same loop on a Get Records with a fault connector. | 204. The fault path ran with `$Flow.FaultMessage` `Too many SOQL queries: 101` and the save kept its changes. |
| 6c | A formula dividing by zero (`div` mode), REST and Collections. | No fault: the saves succeed. No other unhandled non-limit fault was found that a before-save flow can raise. |
| 7 | Account `P68 Master` with flow `P68 Acct`; insert a detail of amount 50; then update the master. | Create: `Description = flow:0`. After the detail insert: `P65Total__c = 50` and `Description = flow:50`: Salesforce runs the master's before-save flow on the roll-up save and keeps its change. |

## Decisions

These change or confirm the design's decisions.

- **D68-01a, elements.** A before-save flow may use: Assignment, Decision,
  Loop, Get Records, formulas, text templates, variables and constants, and
  Update Records only with `inputReference` `$Record` and at least one
  `inputAssignments` (run as assignments to `$Record`). Create Records,
  Delete Records, any other Update Records, Action, Subflow, Screen and
  scheduled paths are refused with `unsupported-option`, "<kind> isn't
  supported in before-save flows" (observation 1a). Custom Error, which
  Salesforce allows, was refused with `runtime-missing` (G68-01) until Plan
  86 added it ([record](plan-86-flow-custom-errors.md)). Assigning the whole `$Record` is refused with
  `unsupported-option` (G68-02). An assignment to `$Record__Prior` or to an
  unknown `$Record` field is refused with `invalid-reference`, as
  Salesforce refuses both (1a, 1c).
- **D68-01b, fields the record can't take.** An assignment to a `$Record`
  field that is a formula, auto number, `Id` or otherwise not updateable is
  refused at activation with `invalid-reference`, as the design says.
  Salesforce activates such a flow and fails the save with
  `INVALID_FIELD_FOR_INSERT_UPDATE` (1c): a deviation, G68-03.
- **D68-02a, order (changes D68-02).** Flows with `triggerOrder` 1–1,000 run
  first, ascending, equal values by API name (case-insensitive); then flows
  without an order, by activation; then 1,001–2,000, ascending, equal values
  by API name (H2, observation 3). Activation time isn't stored and the plan
  adds no migration, so flows without an order run by the active version's
  `deployed_at`, then API name (G68-04).
- **D68-03a, entry conditions.** `filters` name the field without `$Record.`
  and compare it as Plan 67 conditions do, with `filterLogic`; a
  `filterFormula` is a Boolean flow formula. Without
  `doesRequireRecordChangedToMeetCriteria` the flow runs when the record
  meets the conditions after the change; with it, on update only when the
  prior record fails and the new one passes, and on create when it passes
  (2b–2e). `IsChanged` and `ISCHANGED` are false on create (2d, 2e).
- **D68-05a, counting.** Confirmed for single lookups: a 200-row batch with
  one Get Records each succeeds (4a). Salesforce charges a Get Records inside
  a loop once per pass for the batch (60 passes pass, 101 fail); approach B
  charges it once per chunk, so a flow with more than 100 passes (200 in
  Bulk) succeeds here and fails there (G68-05). Bulk chunks keep their
  200-query limit (4c).
- **D68-06a, access.** Confirmed: a flow sets fields the user can't edit or
  read; the value is stored and a field the user can't read stays out of the
  response (5).
- **D68-07a, faults.** An unhandled fault fails the record with the message
  `We can't save this record because the “<flow label>” process failed. Give
  your Salesforce admin these details. ` followed by the fault's detail. For
  a limit, the code is `LIMIT_EXCEEDED` and the detail `CANNOT_EXECUTE_FLOW_TRIGGER:
  <b>Limit Exceeded</b><br>You or your organization has exceeded the maximum
  limit for this feature.` (6a). For any other fault the code is
  `CANNOT_EXECUTE_FLOW_TRIGGER` and the detail is the fault message (not
  observed, 6c; G68-06). `fields` is empty. The `Error ID` suffix is left
  out (G68-07). A governor limit still fails the whole unit, as Plan 65's
  G65-07 records; Salesforce's other rows get "This interview has been
  terminated…" (4b) where this build gives them its unit error (G68-08). A
  fault connector receives `Too many SOQL queries: <n>` and the save
  continues (6b). A flow that can't compile against the current catalog
  fails the save with Plan 67's `The flow can't run: ` and the reasons
  joined with `; ` (D67-11a), code `CANNOT_EXECUTE_FLOW_TRIGGER`;
  Salesforce prevents that case by refusing to delete the field (H4).
- **D68-08a, master saves.** Salesforce runs a master's before-save flows on
  the save after a roll-up change and keeps their changes (7). Plan 68 ran
  none there; [#156](https://github.com/occupysaas/salescompel/issues/156)
  closed that gap (G68-09). The flows see the new totals in `$Record` and the
  earlier ones in `$Record__Prior`. The master's validation rules judge what
  the flows set, then it is written before the triggers, workflow rules and
  sharing of the master save. A failed flow or a refused value fails the
  detail rows that caused the save, as a validation rule of the master does.
  A master that already entered a save in the transaction runs none (D65-07).

## Built

Active before-save flows run on every create and update path. Activation
checks the supported elements and assignment targets (D68-01a, D68-01b).
Each flow runs one interview per matching record, in trigger order, using
the new and prior values to evaluate its entry conditions (D68-02a, D68-03a).
Assignments change the pending record before validation.
Under D68-04 (design), `$Record` holds the pending values from the caller,
defaults and, on update, the stored record, while `$Record__Prior` holds
the stored record on update and is null on create. Each flow writes its
changes to the pending record before the next flow runs, so later flows
see those changes.

Get Records runs in system context without sharing. Each element costs one
query per chunk, save depth and flow version. The charge resets with the
query counter, including retries and Composite subrequest chunks (D68-05a).
Flows can set fields the user cannot edit. Response fields still follow the
user's read access (D68-06a). Fault connectors can handle lookup errors.
Unhandled faults fail the save (D68-07a). Roll-up master saves run the
before-save flows and store their changes (D68-08a). The deviations are G68-01 through G68-09 below.

## Gaps

| Id | Gap |
|---|---|
| G68-01 | Closed by Plan 86. Custom Error elements were refused at activation; Salesforce runs them (400 `FIELD_CUSTOM_VALIDATION_EXCEPTION`, its message). |
| G68-02 | Assigning the whole `$Record` is refused; Salesforce accepts it. |
| G68-03 | Assignments to fields the record can't take are refused at activation; Salesforce fails the save with `INVALID_FIELD_FOR_INSERT_UPDATE` when the assignment runs. |
| G68-04 | Flows without a trigger order run by deployment time of the active version, not activation time. |
| G68-05 | A Get Records inside a loop is charged once per chunk, not once per pass. |
| G68-06 | The error for an unhandled non-limit fault is built from the observed limit shape, not observed. |
| G68-07 | Fault messages leave out Salesforce's `Error ID: …` suffix. |
| G68-08 | When a limit fails a batch, the other rows get the unit's error, not "This interview has been terminated…". |
| G68-09 | Closed by [#156](https://github.com/occupysaas/salescompel/issues/156). No before-save flow ran on a roll-up master save; Salesforce runs them and keeps their changes (D68-08a). |
| G68-10 | A formula field of `$Record` reads as null, without an error. After-save flows, scheduled runs and processes read the calculated value ([D74-02a](plan-74-process-builder.md#decisions)). |

G68-01 is closed by Plan 86; see its [record](plan-86-flow-custom-errors.md).

## Open questions

- Whether a user's direct write to a field they can only read is refused or
  dropped was not settled: flow A rewrote that field on the same save.
- The `Error ID` format and whether its numbers mean anything to an admin.
