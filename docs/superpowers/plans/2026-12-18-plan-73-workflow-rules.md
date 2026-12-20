# Plan 73 — Workflow Rules: implementation plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Active Workflow Rules fire on every save path, with field updates, tasks and time-dependent actions, and admins see in Setup what runs and what doesn't.

**Architecture:**
- **`internal/workflow`** (new) parses `Workflow` files into rules and actions, stores them in tables, and answers "which rules does this object have".
- **`internal/metadeploy`** checks rules, merges deployed files and their children, and runs activation jobs, beside Plan 76's assignment rules.
- **`internal/records`** judges and runs rules in the reserved `workflow-rules` stage, with one second save per round of field updates.
- **`internal/flow/schedule`** claims a new item kind, `workflow`, and hands it to `internal/records`.
- **`internal/platform`, `internal/dryrun`, `web/`** show rules, pending items and gaps.

**Tech Stack:** Go, PostgreSQL 17, pgx v5, Vue 3, the Node acceptance client. One migration, no new dependency.

**Spec:** [docs/superpowers/specs/2026-12-18-plan-73-workflow-rules-design.md](../specs/2026-12-18-plan-73-workflow-rules-design.md) ·
**Record:** `docs/compat/plan-73-workflow-rules.md` (Task 1) ·
**Issue:** [#121](https://github.com/occupysaas/salescompel/issues/121)

## Global Constraints

- **Task 1 first.** Its decisions (D73-xxa) override the design where they differ, each citing its observation. The reference org expires 2027-01-03.
- **Plan 71 (#163) merges first.** Task 1 doesn't wait for it; code tasks start from `main` after it.
- **Partly runnable rules run (maintainer, 2026-12-18).** Email alerts, outbound messages, flow actions, Knowledge publishing, `WorkflowSend`, and tasks for a role or team don't run. The deploy, Setup and the dry run name each. A rule with no runnable action stays inactive.
- **Second save:** system access; runs triggers, hooks, derived fields, roll-ups and sharing; skips custom validation, duplicate rules, assignment rules and flows; counts against no governor limit.
- **Re-evaluation:** at most 5 rounds after the first; a rule fires at most once per save.
- **Lock order:** masters before the detail, always (Plan 63).
- **No cost without rules:** an object without the catalog flag issues no extra query.
- **Package boundaries:** `internal/records` imports neither `internal/flow` nor `internal/platform`; `internal/workflow` imports none of `records`, `metadeploy`, `flow` and `platform`.
- **Migration number** is taken at merge. New tables are owner-written and runtime-readable, with the `tenant_isolation` policy, and are added to `internal/platform/runtime_privileges.go`.
- **Repository rules:** no source file over 500 lines; injected clocks; no test compares elapsed time to a limit; unique top-level test names; no `t.Skip` in gated tests; docs/ui-ux.md for web work; clean room.
- **Local checks:** focused `go test` per task, **with `-race` for anything that starts a goroutine or a worker**, `go vet ./...`, `gofmt -l .`, `scripts/check-file-size.sh`, `scripts/check-dco.sh`. Before pushing, `npm --prefix compat/clients/node run check`.
- Every commit is `git commit -s` with the session's attribution lines.

## Review Focus

1. **Two saves of different details of one master at once, where a rule updates the master.** Expect both to finish, without a deadlock. Pinned by `TestWorkflowMasterLockOrder` (Task 6).
2. **A record stops matching through a save that skips the workflow stage** (an after-save flow updating its own record). Expect its pending action to be dropped when due. Pinned by `TestWorkflowItemRecheckedAtRun` (Task 8).
3. **Deploying a file with one rule to an object that has five.** Expect the other four, and their pending items, untouched. Pinned by `TestWorkflowDeployMerges` (Task 3).
4. **Two rules that update the same field back and forth, both re-evaluating.** Expect the save to finish with each rule fired once. Pinned by `TestWorkflowReevaluationStops` (Task 6).
5. **A Collections create of 3, `allOrNone` false, where row 2 fails.** Expect one task and one pending item each for rows 1 and 3. Pinned by `TestWorkflowPartialSuccessNoDuplicates` (Task 7).

---

### Task 1: Observation, compat record, OpenSpec change

Done by the controller (`sf` for the org); no subagent.

**Files:**
- Create: `docs/compat/plan-73-workflow-rules.md` (layout of `docs/compat/plan-71-subflows-actions.md`); `compat/fixtures/plan-73/` (probe workflows, scripts, `observation-log.md`); `openspec/changes/plan-73-workflow-rules/{proposal.md,design.md,tasks.md,specs/workflow-rules/spec.md}`

**Interfaces:**
- Produces, as D73-xxa decisions: **01a** deploy merging, child types, refusal messages; **02a** firing, blank fields, reparenting, `ISCHANGED`, rules on a master's save; **03a** order of updates, refused values and their error; **04a** what re-evaluation fires and when it stops; **05a** task fields, creator and due date; **07a** re-timing, cancelling, the running user, and whether flows run for a delayed update.

- [ ] **Step 1:** Ask the maintainer to set the Default Workflow User in the org (Setup → Process Automation Settings), or set it by deploy if `WorkflowSettings` allows. Time triggers can't be activated without it.
- [ ] **Step 2:** Run the spec's seven observation groups with rules on Opportunity, Account and Lead named `P73 …`. Start the time triggers first: the shortest offset is an hour. Stop a script when a deploy fails, so no call runs an older rule.
- [ ] **Step 3:** Write the record: sources W1–W5 and S1, observations, decisions, gaps G73-01…, open questions.
- [ ] **Step 4:** Write the OpenSpec change, one requirement per design goal, with scenarios named after the tests below.
- [ ] **Step 5:** Deactivate every probe rule and delete its pending actions. Commit `docs(plan-73): observation, compatibility record and OpenSpec change`.

### Task 2: Parser, storage and the catalog flag

**Files:**
- Create: `internal/workflow/{model.go,parse.go,store.go,load.go}` with tests and `testdata/`; `internal/migration/migrations/00NN_workflow_rules.sql`; `internal/migration/workflow_rules_test.go`
- Modify: `internal/migration/migrate.go`, `internal/metadata/{model.go,catalog.go}`, `internal/platform/runtime_privileges.go`

**Interfaces:**
- Produces:
  ```go
  // package workflow
  type Trigger string // "onCreateOnly" | "onCreateOrTriggeringUpdate" | "onAllChanges"
  type ActionRef struct{ Type, Name string } // Type: FieldUpdate, Task, Alert, OutboundMessage, FlowAction, KnowledgePublish, Send
  type TimeTrigger struct { ID string; Offset int; Unit string /* Hours|Days */; Field string /* "" = rule trigger date */; Actions []ActionRef }
  type Rule struct {
      ID, Object, Name, BooleanFilter, Formula string
      Trigger                                  Trigger
      Position                                 int
      Active, DeclaredActive                   bool
      Criteria                                 []assignment.Criterion
      Actions                                  []ActionRef
      Timed                                    []TimeTrigger
      DeployedBy                               string
  }
  type FieldUpdate struct { Name, Field, Operation, Literal, Formula, Lookup, LookupType, TargetObject string; Reevaluate, Notify bool; Position int }
  type Task struct { Name, AssignedTo, AssignedToType, Subject, Description, Priority, Status, OffsetField string; DueOffset int; Notify bool }
  type Other struct{ Type, Name string } // an action that can't run
  type Set struct { Object string; Rules []Rule; Updates map[string]FieldUpdate; Tasks map[string]Task; Others map[string]Other }
  func Parse(object string, content []byte) (Set, error)
  func Load(ctx context.Context, q formula.Querier, object string) (Set, error)      // everything stored
  func Merge(ctx context.Context, tx pgx.Tx, s Set, by string) error                 // adds or replaces by name, rules inactive
  func Remove(ctx context.Context, tx pgx.Tx, object, kind, name string) error       // ErrInUse when a rule still uses the action
  func SetActive(ctx context.Context, tx pgx.Tx, ruleID string, on bool) error
  func Cached(ctx context.Context, q formula.Querier, snap *metadata.Snapshot, object string) (*Set, error) // as assignment.Active caches
  // package metadata
  // Object gains HasWorkflow bool: an active rule, or any rule with time triggers.
  ```
- Rule ids use the key prefix Task 1's Tooling query shows for WorkflowRule, else `0WR`. A time trigger keeps its id while its offset, unit and field stay the same.
- The migration creates the tables and calls `workflow.Backfill(ctx, tx)`, which merges each tenant's stored `Workflow` files with every rule inactive. A file that doesn't parse is skipped with a notice.

- [ ] **Step 1: Write the failing tests:** `TestWorkflowParse` (W1's sample file, all operations, hours and days, negative offsets, unknown elements ignored), `TestWorkflowParseRefusals` (duplicate names, an action reference without its action), `TestWorkflowMergeKeepsOthers`, `TestWorkflowMergeKeepsIDs`, `TestWorkflowRemoveInUse`, `TestWorkflowBackfill`, `TestWorkflowCatalogFlag` (active; inactive with a time trigger; inactive without), `TestWorkflowTablesSafe` (the runtime check).
- [ ] **Step 2:** `go test -p 1 ./internal/workflow ./internal/migration -run Workflow -count=1` fails.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** Those pass, and so does `go test -p 1 ./internal/metadata ./internal/platform -run 'Catalog|Runtime' -count=1`.
- [ ] **Step 5:** Commit `workflow: parse and store workflow rules`.

### Task 3: Support check and deploy

**Files:**
- Create: `internal/metadeploy/{workflow_check.go,workflow_rules.go}` and tests
- Modify: `internal/metadeploy/{describe.go,validate.go,engine.go,apply.go}`

**Interfaces:**
- Consumes: Task 2.
- Produces:
  ```go
  type WorkflowReason struct{ Rule, Action, Code, Message string }
  type WorkflowReport struct { Runs bool; Reasons, Missing []WorkflowReason } // Missing: actions left out of a rule that runs
  func CheckWorkflowRule(snap *metadata.Snapshot, set workflow.Set, r workflow.Rule) WorkflowReport
  ```
- Reason codes: `criteria-unsupported`, `formula-invalid`, `boolean-filter-invalid`, `time-trigger-invalid` (with `onAllChanges`, outside 0–999, a field that isn't a date), `field-not-updateable`, `value-invalid`, `action-missing`, `no-runnable-action`. Missing codes: `email-not-sent`, `outbound-not-sent`, `assignee-unsupported`, `action-unsupported`. `notifyAssignee` gives a Missing entry, `notification-not-sent`.
- Criteria and formulas follow D73-02: Plan 76's operators for any object, with D73-02a's blanks and dates; `ISNEW`, `ISCHANGED` and `PRIORVALUE` only with `onAllChanges`.
- Deploy merges (D73-01). A declared-active rule that passes is activated; otherwise it is stored inactive with a Warning. A running rule with Missing entries gets a Warning naming each. `recheckWorkflow` fails a deploy that leaves an active rule unable to run, as `recheckAssignment` does.

- [ ] **Step 1: Write the failing tests:** `TestCheckWorkflowRule` (a table over every code), `TestWorkflowDeployMerges` (Review Focus 3), `TestWorkflowDeployActivates`, `TestWorkflowDeployPartialRuleWarns` (a field update plus an alert), `TestWorkflowDeployUnrunnableStaysInactive`, `TestWorkflowDeployBreakingFieldRefused`.
- [ ] **Step 2:** `go test ./internal/metadeploy -run Workflow -count=1` fails.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** Those pass, and so does `go test ./internal/metadeploy -count=1`.
- [ ] **Step 5:** Commit `metadeploy: check, merge and activate workflow rules`.

### Task 4: Child components, retrieve, delete, activation job

**Files:**
- Create: `internal/metadeploy/{workflow_retrieve.go,workflow_destructive.go,workflow_activation.go}` and tests
- Modify: `internal/metadeploy/{describe.go,destructive.go,retrieve.go,manifest.go,list.go,jobs.go}`, `internal/mdapi/split.go`, the migration (job kind `workflow-activation`)

**Interfaces:**
- Produces: `SubmitWorkflowActivation(ctx, q, tenant, user, ruleID string, active bool) (string, error)` and `WorkflowActivationResult(ctx, q, tenant, id string) (WorkflowActivation, error)`, shaped like Plan 76's, with `Report WorkflowReport`.
- `package.xml` and destructive changes accept `Workflow`, `WorkflowRule`, `WorkflowFieldUpdate`, `WorkflowTask`, `WorkflowAlert` and `WorkflowOutboundMessage`, members named `Object.Name`. Describe lists the children under `Workflow`.
- Retrieve returns the stored bytes while one deployed file is the whole set and no rule was switched since, and a generated file otherwise, with each rule's real active state.
- Deleting a rule deletes its pending items. An active rule must be deactivated first (as D76's delete).

- [ ] **Step 1: Write the failing tests:** `TestWorkflowRetrieveBytes`, `TestWorkflowRetrieveMerged`, `TestWorkflowRetrieveOneRule`, `TestWorkflowDestructiveChild`, `TestWorkflowDestructiveInUse`, `TestWorkflowDestructiveDropsItems`, `TestWorkflowActivationJob` (activated, refused, not found, deactivated), `TestWorkflowRoundTrip` (retrieve, deploy to a second tenant, retrieve again).
- [ ] **Step 2:** `go test ./internal/metadeploy -run Workflow -count=1` fails on the new tests.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** `go test -p 1 ./internal/metadeploy ./internal/mdapi -count=1` passes.
- [ ] **Step 5:** Commit `metadeploy: workflow children, retrieve, delete and activation`.

### Task 5: Judging rules in the save

**Files:**
- Create: `internal/records/{workflow.go,workflow_eval.go}` and tests
- Modify: `internal/records/{pipeline.go,slots.go,master_save.go,assignment_eval.go}`

**Interfaces:**
- Consumes: `workflow.Cached`, `Object.HasWorkflow`.
- Produces:
  ```go
  // judge returns the rules that fire, in position order. fired holds rule ids that already fired in this save.
  func (s *saveState) judge(ctx context.Context, set *workflow.Set, fired map[string]bool) ([]workflow.Rule, error)
  // matches decides each rule's criteria for one set of field values; judge calls it for the new and the prior row.
  func (s *saveState) matches(ctx context.Context, rules []workflow.Rule, row, prior map[string]any, isNew bool) ([]bool, error)
  func (s *saveState) workflow(ctx context.Context) error // the stage; Tasks 6 and 7 add the actions
  ```
- `matches` renders Plan 76's predicates over a row of typed bind parameters built from the map, for the new and the prior values alike, so one implementation decides both. `assignmentPredicate` becomes object-neutral and is shared; assignment rules behave as before.
- `snapshotForAfterSlots` also takes the pre-write row when the object's flag is set.
- The stage runs in `maskMasterSave` too (D73-02). It doesn't run on a recursive save, a load or lead conversion.

- [ ] **Step 1: Write the failing tests** (a recording test action stands in for real ones): `TestWorkflowTriggerTypes` (the three types over create, entering, staying and leaving the criteria), `TestWorkflowCriteria` (operators, filter logic, a blank field, formulas with `ISCHANGED`), `TestWorkflowReparentFires`, `TestWorkflowSkippedPaths`, `TestWorkflowMasterRollupFires`, `TestWorkflowNoFlagNoQuery` (counts queries).
- [ ] **Step 2:** `go test ./internal/records -run Workflow -count=1` fails.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** Those pass, and so does `go test ./internal/records -count=1`.
- [ ] **Step 5:** Commit `records: judge workflow rules on save`.

### Task 6: Field updates and re-evaluation

**Files:**
- Create: `internal/records/{workflow_update.go,workflow_master.go}` and tests
- Modify: `internal/records/{pipeline.go,pipeline_save.go,rollup_write.go,workflow.go}`

**Interfaces:**
- Produces:
  ```go
  func (s *saveState) fieldValues(ctx context.Context, set *workflow.Set, fired []workflow.Rule) (own map[string]any, masters []masterUpdate, reevaluate bool, err error)
  func (s *saveState) workflowResave(ctx context.Context, data map[string]any) (changed bool, err error)
  ```
- `maskWorkflowResave` gains `StageRollups` and `StageSharing`. The resave sets `resave`, as the assignment resave does, so it is not an after-save entry; afterwards `s.data` holds the written values for the later stages.
- **Early locks:** when a set can update its master or a field that feeds a roll-up, `validate` locks the record's masters, old and new, even if the caller's data wouldn't.
- Rounds: judge, apply all updates in one resave, and judge again only if an update marked for it changed a value, with the fired rules excluded; stop after 5 further rounds.
- Two updates of one field follow D73-03a: the rule with the higher position, then the action name that sorts last. A refused value fails the save with the field's own error.
- `NextValue` and `PreviousValue` follow the picklist's order and leave the first or last value as it is.

- [ ] **Step 1: Write the failing tests:** `TestWorkflowFieldUpdateOperations`, `TestWorkflowUpdateSkipsValidation`, `TestWorkflowUpdateIgnoresFieldAccess`, `TestWorkflowUpdateDerivedFields` (Stage and Probability), `TestWorkflowUpdateMovesRollup`, `TestWorkflowUpdateOwnerDropsShares`, `TestWorkflowUpdateSeenByAfterSaveFlow`, `TestWorkflowReevaluation`, `TestWorkflowReevaluationStops` (Review Focus 4), `TestWorkflowMasterUpdate`, `TestWorkflowMasterLockOrder` (Review Focus 1; waits on `pg_blocking_pids`, not on time), `TestWorkflowUpdateRefusedValue`.
- [ ] **Step 2:** `go test ./internal/records -run Workflow -count=1` fails on the new tests.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** `go test -race ./internal/records -run 'Workflow|Assign|Rollup|Master' -count=1` passes, and so does `go test -p 1 ./internal/records ./internal/flow/run -count=1`.
- [ ] **Step 5:** Commit `records: workflow field updates and re-evaluation`.

### Task 7: Tasks and pending items

**Files:**
- Create: `internal/records/{workflow_task.go,workflow_queue.go}` and tests
- Modify: `internal/records/{workflow.go,scheduled.go,pipeline_delete.go}`, the migration (item kind `workflow`)

**Interfaces:**
- Produces: in `sc_flow.scheduled_items`, kind `workflow` with `definition_id` the rule id, `path_name` the time trigger id, `version_id` empty, `run_as` the saving user.
  ```go
  func (s *saveState) workflowTasks(ctx context.Context, set *workflow.Set, refs []workflow.ActionRef) error
  func (s *saveState) maintainItems(ctx context.Context, set *workflow.Set, fired []workflow.Rule) error // queue, re-time, cancel
  func workflowDue(t workflow.TimeTrigger, row map[string]any, now time.Time, loc *time.Location) (time.Time, bool)
  ```
- `maintainItems` runs after the last round, on the final values: a fired rule that still matches queues its triggers; for other rules with pending items, not matching or being inactive deletes them, and a changed date field re-times them (D73-07).
- Tasks are created through `Automation.Save` in system mode after the field updates, with D73-05a's fields.
- Deleting a record deletes its items, as for flow paths.

- [ ] **Step 1: Write the failing tests:** `TestWorkflowTask` (assignee kinds, due date from now and from a field, an empty field, `WhoId` and `WhatId`), `TestWorkflowTaskRunsAutomation`, `TestWorkflowQueue` (from now, from a field, before and after, a past date, an empty field), `TestWorkflowRetime`, `TestWorkflowCancelNoLongerMatches` (create-only rules too), `TestWorkflowCancelInactiveOnEdit`, `TestWorkflowOwnUpdateQueuesNothing`, `TestWorkflowDeleteDropsItems`, `TestWorkflowPartialSuccessNoDuplicates` (Review Focus 5).
- [ ] **Step 2:** `go test ./internal/records -run Workflow -count=1` fails on the new tests.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** `go test -p 1 ./internal/records ./internal/bulk ./internal/flow/schedule -count=1` passes.
- [ ] **Step 5:** Commit `records: workflow tasks and time-dependent actions`.

### Task 8: Running delayed actions

**Files:**
- Create: `internal/records/workflow_run.go`, `internal/flow/schedule/workflow.go` and tests
- Modify: `internal/flow/schedule/worker.go`

**Interfaces:**
- Consumes: Tasks 6 and 7.
- Produces:
  ```go
  type WorkflowOutcome struct { Done bool; Retime time.Time /* set: not due yet */; Err *APIError }
  func (t *Tx) RunWorkflowItem(ctx context.Context, ruleID, triggerID, recordID string, now time.Time) (WorkflowOutcome, error)
  ```
- Order inside one transaction: lock the record's masters, lock the record, load the rule (active or not), re-check its criteria and its due time, then field updates with re-evaluation, then tasks, then `EndChunk`. A gone record, rule or trigger, or a record that no longer matches, is `Done` without acting.
- Each item is its own transaction. The worker marks it done, re-times it, or fails it with Plan 70's retries in that transaction. The running user is `run_as`, else the rule's deploying user, else the item fails.
- Workflow items don't go to the flow run log.

- [ ] **Step 1: Write the failing tests** (injected clock): `TestWorkflowItemRuns`, `TestWorkflowItemRecheckedAtRun` (Review Focus 2; no longer matching, and a later date), `TestWorkflowItemDeactivatedRuleRuns`, `TestWorkflowItemGone`, `TestWorkflowItemRetriesThenFails`, `TestWorkflowItemTwoWorkersRunOnce`, `TestWorkflowItemMovesRollup`, `TestWorkflowItemUserGone`.
- [ ] **Step 2:** `go test ./internal/flow/schedule -run Workflow -count=1` fails.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** `go test -race -p 1 ./internal/flow/schedule -count=1` passes, and so does `go test ./internal/platform -run 'Scheduled|Scheduler' -count=1`.
- [ ] **Step 5:** Commit `schedule: run workflow time triggers`.

### Task 9: API and dry run

**Files:**
- Create: `internal/platform/{http_workflow_rules.go,workflow_rules_test.go}`, `internal/dryrun/workflow.go` and test
- Modify: `internal/platform/http_setup_routes.go`, `internal/dryrun/{rules.go,codes.go,metadata.go}`, `docs/migration/dry-run-codes.md`, `api/candidate-openapi.yaml`, the Node operation list and inventory

**Interfaces:**
- Produces, all needing Modify All Data:
  - `GET candidate/workflowRules?object=` → `[{id, object, name, active, declaredActive, trigger, runs, missing}]`, where `missing` counts actions left out;
  - `GET candidate/workflowRules/{id}` → the rule, its criteria, its actions with a `runs` flag each, time triggers, `report`, and at most 200 pending or failed `items` (`id`, `recordId`, `dueAt`, `state`, `attempts`, `error`);
  - `POST …/{id}/activate` and `/deactivate` → the rule, or 409 `WORKFLOW_RULE_NOT_SUPPORTED` with the report;
  - `DELETE …/{id}/items/{itemId}` → 204; 409 while it runs.
- Dry run: one item per active rule of the file. Supported when it runs whole; plus a warning `workflow-action-not-run` naming the missing actions when it runs in part; `automation-inactive` with the first three reasons when it can't.
- End-to-end save tests live here: `TestWorkflowREST`, `TestWorkflowCollections`, `TestWorkflowComposite`, `TestWorkflowBulk`, `TestWorkflowLoadSkips`.

- [ ] **Step 1: Write the failing tests:** those five, and `TestWorkflowRulesAPI` (list, filter, detail, 404 for another tenant), `TestWorkflowRulesAccess`, `TestWorkflowRulesActivate`, `TestWorkflowItemDelete`, `TestDryRunWorkflow` (whole, partial, not runnable, inactive).
- [ ] **Step 2:** `go test -p 1 ./internal/platform ./internal/dryrun -run Workflow -count=1` fails.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** Those pass, and so do `-run OpenAPI` in `./internal/platform` and `go test ./api ./internal/dryrun -count=1`.
- [ ] **Step 5:** Commit `platform: workflow rules API and dry run`.

### Task 10: Setup page

**Files:**
- Create: `web/src/setup/{WorkflowRules.vue,WorkflowRuleDetail.vue,workflow-rules-api.ts,workflow-rule-state.ts}`, `web/test/workflow-rules.test.ts`
- Modify: `web/src/app/{routes.ts,modal-layers.ts}`, `web/src/router.ts`, `web/src/api.ts` (server messages), `web/src/setup/SetupHome.vue`, all five catalogs in `locales/messages/`

**Interfaces:**
- Consumes: Task 9. Follows `AssignmentRules.vue`, `AssignmentRuleDetail.vue` and `FlowScheduled.vue`.
- Produces: `/setup/workflow-rules` (with `?object=`) as the spec sketches it, and `/setup/workflow-rules/:id` as a full-page detail: criteria, actions marked "isn't run" with the reason, time triggers, pending items with a confirmed delete, activate and deactivate. The filter, closing and reload behave as docs/ui-ux.md says.

- [ ] **Step 1: Write the failing tests:** the page mounted without a preloaded state makes the right requests; the filter changes the address; a partly running rule names what is missing; a refused activation shows its reasons; deleting an item confirms and returns the focus; every code has a label in every catalog.
- [ ] **Step 2:** `npm --prefix web test` fails on the new file.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** `npm --prefix web test` and `npm --prefix web run build` pass.
- [ ] **Step 5:** Commit `web: workflow rules in Setup`.

### Task 11: Acceptance, docs, close-out

**Files:**
- Create: `compat/fixtures/plan-73/acceptance/Opportunity.workflow`, `compat/clients/node/src/candidate-workflow-steps.ts` and its test, `web/test/workflow-rules.spec.ts`
- Modify: the step and browser coverage lists, `docs/compatibility.md`, `docs/migration/dry-run-codes.md`, `docs/migrating-from-salesforce.md`, `docs/paths/README.md`, the OpenSpec tasks

- [ ] **Step 1:** Add acceptance step `workflow/rule`: deploy a rule with a field update, a task and a one-hour trigger; save a record; check the change, the task and the pending item; edit the record so it stops matching and check the item is gone; clean up.
- [ ] **Step 2:** Add a Playwright case: an admin opens Workflow rules from Setup, opens a rule, deactivates and activates it, with the axe check.
- [ ] **Step 3:** Update the docs: what runs, what doesn't, and that delayed actions need a scheduler worker.
- [ ] **Step 4:** Run the local checks in Global Constraints. All pass.
- [ ] **Step 5:** Commit `plan-73: acceptance, compatibility and close-out`. After the final review, renumber the migration if `main` moved, push, and open the pull request with `Closes #121` and the `full-ci` label.
