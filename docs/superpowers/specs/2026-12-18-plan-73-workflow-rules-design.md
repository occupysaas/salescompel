# Plan 73 — Workflow Rules: design

Issue: [#121](https://github.com/occupysaas/salescompel/issues/121).
Brief: [docs/paths/plan-73-workflow-rules.md](../../paths/plan-73-workflow-rules.md).
Builds on Plan 65 (the save stages), Plan 70 (the scheduler), Plan 76 (rule
criteria, support check and Setup page) and follows Plan 71
([#163](https://github.com/occupysaas/salescompel/pull/163)), which changes the
same scheduler files: code starts from `main` after that merge.

## Intent

Salesforce ended support for Workflow Rules on 2025-12-31, but existing rules
keep running, and many older orgs depend on them: "when a deal closes, set the
close reason", "seven days before the close date, create a follow-up task".
Today SalesCompel stores them and the dry run calls each active one a blocker.
After this plan such an org can move first and rebuild its automation in Flow
later, or never.

## Goals

- **Rules fire when Salesforce fires them**, for every object SalesCompel
  saves, on every path that runs the save stages: REST, Composite,
  Collections, Bulk and the app.
- **Immediate actions:** field updates and tasks.
- **Time-dependent actions** through Plan 70's scheduler: queued, re-timed and
  cancelled as records change.
- **Nothing is lost quietly.** An action that can't run is named in the
  deploy, in Setup and in the dry run.
- **Deploy, retrieve and delete** of `Workflow` files and of the single rules,
  field updates and tasks in them, with each rule's real active state.
- **Setup → Workflow rules:** every rule with its criteria and actions, why
  it can't run, activate and deactivate, and its pending actions.

## Non-goals

- Creating or editing rules in the app. Salesforce steers new automation to
  Flow, and so do we.
- Outbound messages, flow actions (a closed pilot), Knowledge publishing and
  `WorkflowSend`.
- Sending email alerts, until email templates exist (see D73-06).
- Escalation and auto-response rules, and approval processes (Plan 75). Plan
  75 can reuse the field update and task actions.

## Anti-goals

- A delayed action that fires for a record that no longer qualifies, fires
  twice, or is lost on a restart.
- A rule that runs some of its actions while an admin believes all of them run.
- Two rules that update each other looping until the save times out.
- A save on an object without active rules getting slower.

## Constraints

- Clean room (CLEAN_ROOM.md): behavior from documentation and observation.
- `internal/records` imports neither `internal/flow` nor `internal/platform`.
- No source file over 500 lines; no test compares elapsed time to a limit;
  workers take an injected clock; migrations take their number at merge.
- The reference org expires 2027-01-03. On 2026-12-18 a dry-run deploy of an
  active rule with a field update and a task succeeded there. One with a time
  trigger was refused with "The Default Workflow User must be set before
  activating this workflow rule", so Task 1 needs that setting first.

## What Salesforce documents

Read 2026-12-18. These bind the decisions below.

- **W1** [Workflow metadata type](https://developer.salesforce.com/docs/platform/api-metadata/references/meta-types/metadata-workflow.html):
  rule triggers `onCreateOnly`, `onCreateOrTriggeringUpdate` and
  `onAllChanges`; the action types and their fields; time triggers in hours
  or days from a date field; re-evaluation cascades at most 5 times.
- **W2** [Workflow Considerations](https://help.salesforce.com/s/articleView?id=platform.workflow_rules_considerations.htm&type=5):
  field updates run first, then the other actions, in no promised order. A
  condition on a field without a value isn't met. Reparenting a record
  triggers rules even when the criteria were already met.
- **W3** [Considerations for Field Update Actions](https://help.salesforce.com/s/articleView?id=platform.workflow_field_update_considerations.htm&type=5):
  updates ignore field-level security and don't run custom validation,
  assignment, auto-response or escalation rules. A detail record can update
  its master.
- **W4** [Field Updates That Reevaluate Workflow Rules](https://help.salesforce.com/s/articleView?id=platform.workflow_field_updates_reevalute_wf.htm&type=5):
  only a changed value re-evaluates, only rules on the same object, and only
  rules that didn't fire before.
- **W5** [Considerations for Time-Dependent Actions](https://help.salesforce.com/s/articleView?id=platform.workflow_time_action_considerations.htm&type=5):
  changing the date re-times; no longer matching cancels; deleting the record
  cancels; a time in the past runs soon; an empty date is ignored;
  deactivating a rule leaves its pending actions until the record is edited;
  0–999 hours or days, in the org's time zone; not allowed with
  `onAllChanges`.
- **S1** (Plan 65's record): workflow rules are step 10. After a field update,
  before and after update triggers run once more, and custom validation,
  duplicate rules and flows don't.

## Approaches

### The engine

- **A. A small engine of its own (chosen).** `internal/workflow` parses the
  file into tables, checks what can run and decides which rules fire.
  `internal/records` runs the actions in the reserved `workflow-rules` stage,
  with the `maskWorkflowResave` mode Plan 65 prepared. More code than B, and
  each documented quirk has one clear place.
- **B. Translate each rule into a flow** and use the flow runtime, as
  Salesforce's own migration tool does. Less new code, but rules differ where
  it matters: their place in the save, no validation after an update,
  re-evaluation, and cancelling on an edit. Errors and Setup would also show
  flows nobody wrote. Rejected.
- **C. Read the stored XML on every save.** No tables, but every save would
  pay for it. Rejected.

### Delayed actions

- **A. Plan 70's queue and workers with a new item kind (chosen).** Leases,
  retries, downtime and tenant rotation are already solved there.
- **B. A second queue and worker.** Cleaner names, the same hard problems
  twice. Rejected.

## Decisions

Those marked *my call* aren't documented or decided elsewhere.

### D73-01 Storage and activation

- New tables in `sc_setup`, shaped like Plan 76's: rules (object, name,
  trigger type, filter, criteria, formula, position, active, declared active),
  their immediate and timed action references, and the field updates, tasks
  and other actions of the file. The runtime role only reads them.
- Every rule is checked as a whole at deploy and again at activation. Deploying
  an active rule that can't run stores it inactive with a Warning, as Plans 66
  and 76 do. The migration loads already stored files with every rule
  inactive.
- **A deploy merges** (*my call*; Task 1 confirms it). Rules and actions the
  file holds are added or replaced by name; those it leaves out stay. They go
  only through a destructive change, as fields of a custom object do. Plan
  76's replace-all would let a deploy of one rule drop the others and their
  queued work.
- `WorkflowRule`, `WorkflowFieldUpdate`, `WorkflowTask`, `WorkflowAlert` and
  `WorkflowOutboundMessage` can be named in `package.xml` and destructive
  changes. Retrieve returns the deployed bytes while one file is the whole
  set, and a merged file otherwise, as for custom objects.
- A rule keeps its identity by object and name. Deleting a rule or a time
  trigger deletes its pending items. Deleting an action a rule still uses is
  refused.

### D73-02 When a rule fires

- The rules of one object are read once per transaction and catalog revision,
  as flow listings are. The catalog carries a flag per object, as
  `HasActiveValidationRules` does: it has an active rule, or any rule with
  time triggers, whose items an edit may have to delete. Without the flag a
  save issues no extra query.
- Each active rule is judged on the record as saved, after assignment rules:
  - `onCreateOnly`: on create;
  - `onAllChanges`: on create and on every update;
  - `onCreateOrTriggeringUpdate`: on create, and on an update when the prior
    values didn't meet the criteria, or when the record was reparented (W2).
- Criteria items and filter logic follow Plan 76's operators, opened to every
  object. One implementation decides both the new and the prior values, so the
  two can't disagree. A formula uses the validation-rule context, with
  `ISNEW`; `ISCHANGED` and `PRIORVALUE` only with `onAllChanges`, where
  Salesforce allows them (Task 1 confirms), since they mean nothing when a
  pending item is checked later. A formula that errors for a record
  doesn't fire (*my call*, as D76-07).
- All rules are judged first, then actions run (*my call*; Task 1 checks
  whether an earlier rule's update changes what a later rule sees).
- **They run on a master's save after a roll-up** (*my call*, from S1's "the
  parent's save procedure"; Task 1 confirms), because rules on a roll-up total
  are common. The prior values are those of D65-02, and an update is a second
  save under the lock the master save already holds.
- They don't run on recursive saves (G65-11), data loads or lead conversion.
  D73-07 says how pending items stay right on those paths.

### D73-03 Field updates

- Operations: literal value, formula, blank, next or previous picklist value,
  and a user or record type by name.
- All updates of the rules that fired are applied in one second save of the
  record, in system access. It runs before and after update triggers, the
  object's own hooks and derived fields, roll-ups, and the sharing change of a
  new owner. It skips custom validation, duplicate rules, assignment rules and
  flows (S1, W3). `maskWorkflowResave` lacks the roll-up and sharing stages,
  so it gains them: the outer save planned its own from the caller's data and
  would miss a change of `Amount` or `OwnerId`. It is part of the save that
  entered and counts against no limit, as the assignment resave does.
- Two updates of one field: the last in file order wins (*my call*; W3 calls
  it unpredictable).
- A value the field refuses fails the save with the field's error, named after
  the rule (Task 1 observes the shape).
- **Master updates.** `targetObject` updates a field of the master through a
  master-detail relationship SalesCompel has. It runs the master's triggers,
  not its workflow rules (W4).
- **Lock order.** Plan 63 locks a master before its detail, and this stage
  runs after the detail is written. So when an object's active rules can
  update its master, or a field that feeds a roll-up, every save of that
  object locks its masters in `validate`, before any rule is judged. Other
  objects take no extra lock. A field update can't change the master itself.

### D73-04 Re-evaluation

- If an update marked `reevaluateOnChange` changed a value, the object's rules
  are judged again. Only rules that haven't fired in this save may fire. After
  5 rounds it stops without an error (W1, W4).
- Each round's updates are one more second save.

### D73-05 Tasks

- A task is created after the field updates, in system access, through the
  normal save path, so its own automation runs. It is related to the record
  (`WhoId` for a Lead or Contact, else `WhatId`).
- Assignee: the record's owner, its creator, a named user, the account's
  owner or creator. A role or team assignee needs people SalesCompel can't
  pick (*my call*), so it counts as an action that can't run.
- Due date: the offset in days from the run date or from the named date field,
  in the org's time zone. An empty date field gives no due date (*my call*).
- `notifyAssignee` sends nothing yet; it is a gap, shown in Setup.

### D73-06 Actions that can't run

- **Email alerts can't run yet.** Every alert names an email template, and
  templates are Plan 79 ([#141](https://github.com/occupysaas/salescompel/issues/141)),
  claimed and open. Outbound messages and the other types are out of scope.
- **The rule runs without them (maintainer, 2026-12-18).** Its field updates
  and tasks still work. The deploy gives a Warning naming each missing action, Setup marks it,
  and the dry run reports the rule with a code of its own,
  `workflow-action-not-run`. Plan 76 treats its notification email this way.
- A rule left with no action that can run stays inactive, reported as
  `automation-inactive`.
- Keeping the whole rule inactive until every action can run was considered.
  It never runs a rule halfway, but it loses the field updates of every rule
  that also sends mail.

### D73-07 Time-dependent actions

- A rule that fires queues one item per time trigger, in the save's own
  transaction, due at the offset from the field, or from now for the rule
  trigger date. An empty field queues nothing.
- On a later save of the record:
  - if the rule no longer matches, or is inactive, its pending items are
    deleted;
  - if the trigger's date field changed, the item is re-timed; a time in the
    past runs at the next poll.
- This holds for `onCreateOnly` rules too: they aren't judged to fire again,
  but their pending items are still cancelled and re-timed (W5).
- Immediate field updates come first: a rule whose own update makes the record
  stop matching queues nothing (W5).
- **The worker checks again before it acts.** Saves that skip the workflow
  stage (an after-save flow updating its own record, a second update in one
  Composite request, a data load, a master update) leave items untouched. So
  a due item whose record no longer matches is deleted, and one whose date
  field now gives a later time is re-timed. Only a date moved *earlier* by
  such a save is missed until the next ordinary edit; that is a gap.
- Deleting the record deletes its items. Undelete doesn't restore them.
- The worker runs an item in one transaction as the user who queued it,
  falling back to the rule's deploying user (*my call*; Salesforce uses the
  Default Workflow User, which SalesCompel doesn't have). It locks the
  masters first, then the record, and runs the field updates, re-evaluation and
  tasks of D73-03 to D73-05 on the stored record, with roll-ups, sharing and
  the masters' own saves. After-save flows don't run for it unless Task 1 shows
  they do.
- Items run even if the rule was deactivated meanwhile (W5). Failures retry
  and then show as failed, as Plan 70's do, with the error in Setup.
- `onAllChanges` with time triggers is refused, as are offsets outside 0–999
  (a minus sign means before).

### D73-08 Setup, API and dry run

- `candidate/workflowRules` endpoints: list, detail, activate, deactivate, and
  list and delete pending items. All need Modify All Data. The page follows
  docs/ui-ux.md and Plan 76's page.
- The dry run reports an active rule that can run as supported, and drops
  `automation-inactive` for it.

```text
Workflow rules                               Object [ All objects  v ]
Name                Object        Active   Runs
Closed won tidy-up  Opportunity   Yes      Can run
Renewal reminder    Opportunity   Yes      1 action isn't run: email alert
Send to billing     Opportunity   No       Can't run: outbound message
```

## Task 1: observation (before the code tasks)

On the reference org, with probe rules in `compat/fixtures/plan-73/` on
Opportunity and Lead, deactivated afterwards:

1. **Deploy and activation:** whether a file that leaves rules out keeps them;
   what deploy refuses, and with what words: time triggers on `onAllChanges`,
   offsets out of range, a missing action, a read-only field, `ISCHANGED`
   outside `onAllChanges`.
2. **Firing:** the three trigger types over create, a matching and a
   non-matching update; a blank field in a criterion; reparenting; a rule on
   Account whose criterion is a roll-up of Opportunity.
3. **Order:** two rules where the first's update makes the second match, with
   and without re-evaluation; two updates of one field; the 5-round stop.
4. **Field update effects:** a value a validation rule forbids; a hidden
   field; Stage and its Probability; a value the field refuses.
5. **After-save flows:** which values they see after a field update.
6. **Tasks:** fields, assignee, due date, who created them.
7. **Time triggers:** a past date, re-timing, no longer matching (for a
   create-only rule too), deactivation and delete, with real waiting; which
   user runs them, and whether after-save flows run.

Results go to `docs/compat/plan-73-workflow-rules.md`. One that contradicts a
decision changes it there before the code tasks start.

## Testing

- Parser and checker tests over real files, including each refusal.
- Database tests of firing, the second save and what it skips, roll-ups and
  shares after a field update, re-evaluation and its stop, master updates,
  tasks, two concurrent saves of details of one master, and partial success: a
  replayed chunk leaves one set of changes and one queued item.
- Deploy tests: merging a partial file, destructive changes of one child, and
  retrieve after both.
- Worker tests with an injected clock: due, re-timed, cancelled, deactivated,
  record gone, retry, two workers, and a record changed by a save that skipped
  the stage.
- Platform tests through REST, Collections, Composite and Bulk; access to the
  endpoints; a check that an object without rules issues no extra query.
- Web tests, a Playwright case and an acceptance step: deploy a rule with a
  field update, a task and a one-hour trigger, save a record, and see the
  change, the task and the pending item.

## Left to the builder

- Table and column names, and how criteria are evaluated on prior values.
- How the scheduler tells item kinds apart, within Plan 70's lease rules.
- File layout within the package boundaries.
