# Plan 73 — Workflow Rules

The [design](../superpowers/specs/2026-12-18-plan-73-workflow-rules-design.md)
says what the runtime does. This record holds what it is based on: the
Salesforce documentation, the observations made on the reference trial org on
2026-12-18 (Task 1), and the decisions, gaps and open questions that follow.
The probes are in [`compat/fixtures/plan-73/`](../../compat/fixtures/plan-73/):
`scripts/` builds, deploys and calls, and `results/` holds each deploy's
outcome and each run's requests and responses.

## Sources

All read 2026-12-18.

- **W1:** *Workflow*, Metadata API Developer Guide.
- **W2:** *Workflow Considerations*,
  <https://help.salesforce.com/s/articleView?id=platform.workflow_rules_considerations.htm&type=5>.
- **W3:** *Field Update Considerations*,
  <https://help.salesforce.com/s/articleView?id=platform.workflow_field_update_considerations.htm&type=5>.
- **W4:** *Field Updates That Reevaluate Workflow Rules*,
  <https://help.salesforce.com/s/articleView?id=platform.workflow_field_updates_reevalute_wf.htm&type=5>.
- **W5:** *Time-Dependent Action Considerations*,
  <https://help.salesforce.com/s/articleView?id=platform.workflow_time_action_considerations.htm&type=5>.
- **S1:** *Triggers and Order of Execution* (the [Plan 65 record](plan-65-order-of-execution.md)).
- **O:** the reference trial org (API 67.0), as a System Administrator. Its
  Default Workflow User was set to that user for group 7.

## Observations

**1. Deploy and activation**

| # | Deployed | Result |
|---|---|---|
| 1a | a file with one of an object's two rules | the other rule stays |
| 1b | `ISCHANGED`, `PRIORVALUE` or `ISNEW` with `onCreateOnly` or `onCreateOrTriggeringUpdate` (`ISNEW` and `PRIORVALUE` tried with the second only) | "Function ISNEW may not be used in this type of formula" |
| 1c | `ISCHANGED` with `onAllChanges` | accepted |
| 1d | a reference to a missing action | "In field: name - no WorkflowFieldUpdate named Opportunity.P73_Nope found" |
| 1t | `ISNEW`, `ISCHANGED` or `PRIORVALUE` in a field update's formula, whatever the rule's trigger type | accepted |
| 1u | a field update whose formula gives text for a currency | "Formula result is data type (Text), incompatible with expected data type (Currency)." |
| 1v | a text field as a task's `offsetFromField` | "Invalid offsetFromField, 'Opportunity.NextStep'" |
| 1w | a checkbox criterion `True`, `true`, `1` or `0` | accepted |
| 1s | a rule naming an action deployed earlier and not in the file | accepted; in another case (`p73_next`) it is refused as in 1d |
| 1e | an update of `ExpectedRevenue` | "Invalid target field for field update." |
| 1f | neither criteria nor formula | "Criteria or formula required on workflow rule" |
| 1g | both | "Criteria and formula cannot both be specified on workflow rule" |
| 1h | an active rule without actions | accepted |
| 1i | a time trigger on `onAllChanges`, inactive | "You cannot add time-dependent workflow actions with this option." |
| 1j | an active time trigger without a Default Workflow User | "The Default Workflow User must be set before activating this workflow rule." |
| 1k | `timeLength` 1000, inactive | accepted |
| 1l | a text field as `offsetFromField` | "Invalid offsetFromField, 'Opportunity.NextStep'" |
| 1m | `Literal` on a number, date or text field | accepted, even an unknown `StageName` and 81 characters for an 80-character field |
| 1n | `Literal` on a currency | refused ("An invalid option has been chosen.") |
| 1r | `Literal` `1` or `true` on a Lead checkbox | accepted |
| 1o | a date criterion `2030-01-01` | "Invalid date (Valid date format 12/18/2026)" |
| 1p | `1/1/2030` on a date or date-time, `1/1/2030 12:00 AM` on a date-time, and `TODAY` | accepted |
| 1q | `1/1/2030, 12:00 AM` on a date-time | refused, although the message shows that form |

**2. Firing**

- 2a. `onCreateOnly` fires once. `onCreateOrTriggeringUpdate` fires on create
  and on entering the criteria, not while they stay met. `onAllChanges` fires
  on every matching save, also one that changes nothing.
- 2b. A still-matching Opportunity moved to another Account fires an
  `onCreateOrTriggeringUpdate` rule again.
- 2c. An Account rule on a roll-up total fires when a child's save changes it.
- 2d. **A blank is lower than every value, and not zero.** Blank numbers, text
  and date-times match `lessThan` any value, `equals` an empty value,
  `notEqual` and `notContain`; they don't match `equals 0`, `greaterThan -1`
  or `greaterOrEqual 0`.

**3. Order**

- 3a. Rule 2's criterion needs rule 1's update. Without `reevaluateOnChange`
  it doesn't fire; with it, it does. So every rule is judged before any update.
- 3b. Eight chained re-evaluating rules stop after six: the first pass and 5
  rounds. No error.
- 3c. An `onAllChanges` rule whose update re-evaluates itself fires once.
- 3d. Two rules update one field: the rule **created** last stands, whatever
  the file's order or the names.
- 3e. One rule has two updates of one field: the update whose name sorts last
  stands, whatever order the rule lists them in.

**4. Field update effects**

- 4a. `StageName` set to Closed Won also sets Probability 100, the forecast
  category, `IsWon` and `IsClosed`.
- 4b. A value that a custom validation rule forbids is saved; the same value
  from the caller is refused.
- 4c. `Null` on a required field fails the save: 400
  `REQUIRED_FIELD_MISSING`, "Required fields are missing: [Name]". The rule
  isn't named.
- 4d. A new Amount moves the Account's roll-up.

**6. Tasks**

- 6a. The task takes its subject, status, priority and description from the
  action, `IsReminderSet` true and `TaskSubtype` Task. `WhatId` is the
  record, or `WhoId` for a Lead. The saving user created it.
- 6b. `ActivityDate` counts from today in the org's time zone, or from the
  named field.

**7. Time triggers** (read on Setup's Time-Based Automations page)

- 7a. A trigger from a date field is due at midnight org time. A past date is
  queued with its past due time.
- 7b. A record that no longer matches loses its item. When it matches again,
  a triggering rule queues a new one and a create-only rule doesn't.
- 7c. Moving the date moves the item. Deleting the record deletes it.
- 7d. After the rule is deactivated, editing the record deletes its item; an
  untouched record keeps it.
- 7e. Due items run in batches on the hour: those due between 02:48 and 02:50
  UTC ran at 02:59:59, and past or due ones queued at 01:49 ran at 01:59:59.
- 7f. The untouched record's item ran although its rule had been off for an
  hour. The items cancelled in 7b and 7d never ran.

Not observed: what after-save flows see (S1 puts them later), master field
updates (the org allows no custom object, and so no master-detail), and the
running user of a delayed action (the org has one usable user).

## Decisions

- **D73-01a (confirms D73-01).** Deploys merge (1a). The checks refuse 1b, 1d
  to 1g, 1i, 1l and 1n at deploy. An active rule with no action (1h) is
  `no-runnable-action` and stays inactive, since it would do nothing. An offset
  over 999 stays refused at activation, as W5 says; 1k was inactive.
- **D73-02a (changes D73-02).** In a rule's own formula,
  `ISNEW` needs `onAllChanges`, like `ISCHANGED`; a field update's formula may
  always use them (1t). Blanks follow 2d, which Plan 76's filters don't. Date criteria
  take the US form with or without a time, and relative date words.
- **D73-03a (changes D73-03).** Two rules: the rule created last stands. One
  rule: the last action name stands (3d, 3e). A refused value fails the save
  with the field's own error, and the rule isn't named (4c).
- **D73-04a (confirms D73-04).** 3a to 3c.
- **D73-05a (confirms D73-05)**, with the reminder set (6a).
- **D73-07a (confirms D73-07).** 7a to 7f. SalesCompel's worker runs an item
  when it is due, up to an hour earlier than Salesforce's batches (7e).

- **D73-09 (assumed)** On any object, `RecordTypeId` criteria accept a comma-separated
  list of 15- or 18-character IDs, developer names and labels. Each value is
  trimmed and compared case-insensitively. `equals` matches any value and
  `notEqual` matches none. Approval criteria share this behavior (D75-21).

## Gaps

| Gap | What differs |
|---|---|
| G73-01 | Email alerts don't run until templates exist ([#141](https://github.com/occupysaas/salescompel/issues/141)). Deploy, Setup and the dry run name them. |
| G73-02 | Flow actions, Knowledge publishing and `WorkflowSend` don't run. Outbound messages run since [Plan 98](plan-98-outbound-messages.md). |
| G73-03 | A task for a role or a team isn't created. Nor is one that could never exist: for the owner of an object without owners, for the account of an object without an account, or related to an object that tasks can't relate to. Deploy, Setup and the dry run list it as an action that doesn't run, and the save skips it. A task for the account of a record whose account is empty is skipped without a notice; not observed. |
| G73-04 | `notifyAssignee` sends nothing. |
| G73-05 | No Default Workflow User: delayed actions run as the user whose save queued them, else the user who deployed the rule. |
| G73-06 | A save that skips the workflow stage and moves a date *earlier* leaves the delayed action at its old time until the next ordinary edit. |
| G73-08 | Criteria dates are read as month/day/year, the form the (US) reference org takes. An export from an org with another locale may hold day/month/year; `2/1/2030` is then read wrongly, and `31/1/2030` is refused. |
| G73-09 | A rule may name its action in another case. Salesforce refuses that (1s). |
| G73-10 | `1/1/2030, 12:00 AM` is accepted in a date-time criterion; Salesforce refuses the comma (1q). |
| G73-11 | An update formula of the wrong type (1u) leaves the rule inactive with a Warning. Salesforce refuses the deploy. |
| G73-07 | Rules don't run on a later save of a record already saved in the same transaction, by automation or by a later Composite subrequest (G65-11, [G69-08](plan-69-after-save-flows.md#gaps)), on data loads or on lead conversion. |
| G73-12 | A percent field set by a formula that returns 0.25 stores 25 percent. Not observed on the reference org. Plan 64's default formulas do the opposite ([G64-04](plan-64-formula-functions-defaults.md)). |
| G73-13 | In a partial-success batch, a refused row can fail a good one: when both count in the totals of one master, and a rule of that master refuses a total only the refused row pushed over. Validation rules on a master behave this way too. |
| G73-14 | A `package.xml` that names single rules or actions limits the deploy to them, but the dry run reports every active rule of the file. |
| G73-15 | An ordinary edit deletes the pending actions of rules that are switched off (7d). An update made by a delayed action keeps them; not observed. |
| G73-16 | Of two updates of one field only the one that stands (D73-03a) is worked out, and only it can re-evaluate rules. The names of two actions of one rule are compared byte by byte, so `a` sorts after `Z`. Not observed. |
| G73-17 | At the end of a save, the masters whose totals changed are saved details first, so that a master of masters is saved once, with their final values. Salesforce's order wasn't observed. |
| G73-18 | A `Workflow` file of an object that SalesCompel only stored, and didn't create, stays when that object is deleted. |

## Tests

Where to start reading. Database tests need `TEST_DATABASE_URL`,
`TEST_RECORDS_URL` and `TEST_IDENTITY_URL`.

| Area | Tests |
|---|---|
| Deploy, retrieve, delete | `TestWorkflowDeployMerges`, `TestWorkflowDeployHardErrors`, `TestWorkflowDeployPartialRuleWarns`, `TestCheckWorkflowTaskTarget`, `TestWorkflowRoundTrip`, `TestWorkflowDestructiveInUse` (`internal/metadeploy`) |
| Firing | `TestWorkflowTriggerTypes`, `TestWorkflowCriteria`, `TestWorkflowReparentFires`, `TestWorkflowMasterRollupFires`, `TestWorkflowSkippedPaths`, `TestWorkflowNoFlagNoQuery` (`internal/records`) |
| Field updates | `TestWorkflowUpdateDerivedFields`, `TestWorkflowUpdateSameField`, `TestWorkflowUpdateSkipsValidation`, `TestWorkflowReevaluationStops`, `TestWorkflowMasterUpdate`, `TestWorkflowMasterLockOrder` (`internal/records`) |
| Tasks | `TestWorkflowTask`, `TestWorkflowTaskDetailOwner`, `TestWorkflowTaskDueDateAtClockChange`, `TestWorkflowPartialSuccessNoDuplicates` (`internal/records`) |
| Delayed actions | `TestWorkflowQueue`, `TestWorkflowRetime`, `TestWorkflowCancelNoLongerMatches`, `TestWorkflowDue` (`internal/records`); `TestWorkflowItemRuns`, `TestWorkflowItemRecheckedAtRun`, `TestWorkflowItemRetriesThenFails`, `TestWorkflowItemTwoWorkersRunOnce` (`internal/flow/schedule`) |
| Every write path | `TestWorkflowREST`, `TestWorkflowCollections`, `TestWorkflowComposite`, `TestWorkflowBulk`, `TestWorkflowLoadSkips` (`internal/platform`) |
| API and dry run | `TestWorkflowRulesAPI`, `TestWorkflowRulesAccess`, `TestWorkflowItemDelete`, `TestDryRunWorkflowStoredAction` (`internal/platform`); `TestDryRunWorkflow` (`internal/dryrun`) |

The acceptance step `workflow/rule`
(`compat/clients/node/src/candidate-workflow-steps.ts`, fixture in
`compat/fixtures/plan-73/acceptance/`) and the Playwright case "workflow rules
journey en_US" (`web/test/workflow-rules.spec.ts`) run in CI only; this record
claims no result for them.
