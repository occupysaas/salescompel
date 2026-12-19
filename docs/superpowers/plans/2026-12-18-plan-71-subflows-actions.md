# Plan 71 — Subflows, Send Email and flow errors: implementation plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Flows that call subflows or send email activate and run, and every unhandled flow failure is listed in Setup and reported by email.

**Architecture:**
- **`internal/flow`** compiles `subflows` and `actionCalls` into new boundary nodes, beside record elements.
- **`internal/flow/run`** runs a subflow as a nested batch on the parent's budget, limits and transaction.
- **`internal/records`** binds an `Outcomes` sink to the transaction (flow failures and email reservations) that survives rollback, and an email seam that `internal/platform` implements.
- **`Store.withinTx`**, the one owner of REST, Composite, Bulk and scheduler transactions, flushes the sink after commit or rollback.
- **`internal/mail/outbox`**, a leased worker modeled on `internal/flow/schedule`, sends committed outbox rows from `serve`.

**Tech Stack:** Go, PostgreSQL 17, pgx v5, Vue 3 (`web/`), the Node acceptance client (`compat/clients/node`). One migration, no new dependency.

**Spec:** [docs/superpowers/specs/2026-12-18-plan-71-subflows-actions-design.md](../specs/2026-12-18-plan-71-subflows-actions-design.md) ·
**Record:** `docs/compat/plan-71-subflows-actions.md` (Task 1) ·
**Issue:** [#119](https://github.com/occupysaas/salescompel/issues/119)

## Refinements of the spec

Reading the code changed five details, and Task 1's observations a sixth. Where they differ, this plan wins.

1. **Sent outbox rows stay for 24 hours as `sent`, with the message cleared.** The spec deletes them at once. The flush refunds a reservation whose outbox row is gone, so deleting a row the worker already sent would refund mail that went out. The hourly error-email cap also counts these rows.
2. **The allowance is reserved on a small pool of its own** (2 connections). A save already holds a connection; taking a second from the same pool deadlocks when the pool is full, and always with one scheduler worker.
3. **The routes are `candidate/flowFailures` and `candidate/flowErrorEmail`**, beside `candidate/flows` and not under it, where they would collide with flows of those names.
4. **The error-email setting lives in `sc_flow.settings`.** The request role can't write `sc_catalog.settings`.
5. **Before-save failures are logged too**, with source `before-save`. The spec's list of sources omits them, but its goal is every failed interview.
6. **A subflow has no fault path and no savepoint of its own** (D71-01a, D71-02a). A failed child always fails its parent, and the existing replay undoes that interview. `Automation.Nested` is dropped.

## Global Constraints

- **Task 1 first.** Its decisions (D71-xxa) override the design where they differ, each citing its observation. The controller rules on them before Task 2. The trial org expires 2027-01-03.
- **Scope (maintainer, 2026-12-18):** subflows and `emailSimple` run. Every other `actionType` is refused at activation with `unsupported-option`, naming the type. Before-save flows keep refusing both elements.
- **No mail for rolled-back work.** A flow's email is only ever an outbox row written in the flow's own transaction. Plan 52's REST `emailSimple` is unchanged.
- **Limits.** A subflow shares its parent's governor limits, step budget (`maxSteps`) and memory cap (`maxInterviewBytes`). Nesting is at most 25 unless D71-02a says otherwise.
- **Error emails:** not charged to the daily allowance, at most 10 per flow version per hour per tenant, one email per flow version per flush.
- **Run log:** 30 days and at most 10,000 rows per tenant. Reading and deleting need Modify All Data.
- **Package boundaries:** `internal/records` imports neither `internal/flow` nor `internal/platform`; `internal/flow` doesn't import `internal/platform`.
- **Migration number** is taken at merge (CONTRIBUTING.md "Migration numbers"). Tables get tenant row-level security like `sc_flow.scheduled_items`.
- **Repository rules:** no source file over 500 lines; workers take an injected clock; no test compares elapsed time to a limit; top-level test names are unique across packages; no `t.Skip` in gated tests; web work follows docs/ui-ux.md; clean room (documentation and observation only).
- **Local checks:** focused `go test` per task, `go vet ./...`, `gofmt -l .`, `sh scripts/check-file-size.sh`, `sh scripts/check-dco.sh <base> HEAD`, web type check and build for Task 9. Before pushing, `npm --prefix compat/clients/node run check`. Full acceptance and Playwright run in CI.
- **Test database:** container `sc-p71-pg` on 127.0.0.1:55471. Suites sharing it run with `-p 1`.
- Every commit is `git commit -s` with the session's attribution lines.

## Review Focus

1. **A Send Email with `logEmailOnSend` in a flow on Task.** Logging creates a Task, which starts the flow again. Expect the save depth limit to stop it with an error, never a hang. Pinned by `TestFlowEmailLogRecursionStops` (Task 6).
2. **A Collections create of 3, `allOrNone` false, where row 2's flow fails.** Expect one log entry for row 2 and none for rows 1 and 3, however often the chunk replays. Pinned by `TestFlowFailureLoggedOncePerRow` (Task 5).
3. **The worker dies after the relay accepted a message.** Expect the retry to carry the same Message-ID, so mail systems can drop the duplicate. Pinned by `TestOutboxReclaimKeepsMessageID` (Task 7).
4. **The daily allowance used up halfway through a batch.** Expect the remaining interviews to take their fault path, and the count never to pass the maximum. Pinned by `TestFlowEmailAllowanceExhausted` (Task 6).
5. **A child flow changed after the parent activated so that an input no longer exists.** Expect the parent to run with that input ignored (D71-02a), and a changed type to fail the interview naming the variable, never a server error. Pinned by `TestSubflowChangedChild` (Task 4).

---

### Task 1: Observation, compat record, OpenSpec change

Done by the controller (`sf` for the org, a browser for the docs); no subagent.

**Files:**
- Create: `docs/compat/plan-71-subflows-actions.md` (layout of `docs/compat/plan-70-scheduled-flows.md`); `compat/fixtures/plan-71/` (probes as new versions of the five existing definitions, scripts reusing `compat/fixtures/plan-70/scripts/obs.sh`, `observation-log.md`); `openspec/changes/plan-71-subflows-actions/{proposal.md,design.md,tasks.md,specs/flows/spec.md}`

**Interfaces:**
- Produces these decisions, which later tasks name:
  - **D71-01a:** element names the Metadata API accepts in `subflows` and `actionCalls`; how automatic subflow and action outputs are referenced (written `<Element>.<container>.<name>` below); what deploy refuses.
  - **D71-02a:** nesting limit, the child's running mode, the messages for a missing, inactive or failing child, and whether a failed child's writes are kept.
  - **D71-03a:** `emailSimple` outputs, whether flow mail needs the Send Email permission in system context, and what a later rollback does to it.
  - **D71-06a:** error-email recipients, count per failed batch, subject and body.

- [ ] **Step 1:** Read the Help and Metadata API pages for subflows, Send Email, flow error emails and failed interviews. Record URLs and access dates.
- [ ] **Step 2:** Run the spec's five observation groups. Save scripts and responses without tokens.
- [ ] **Step 3:** Write the record: sources, probes, observations, D71-xxa decisions, gaps G71-01…, open questions. Log one gap per refused core action.
- [ ] **Step 4:** Write the OpenSpec change, one requirement per design goal, with scenarios named after the tests below.
- [ ] **Step 5:** Restore each probe definition's earlier active state. Commit `docs(plan-71): observation, compatibility record and OpenSpec change`.

### Task 2: Checker — subflows, Send Email, activation targets

**Files:**
- Create: `internal/flow/compile_calls.go`, `internal/flow/compile_calls_test.go`, `internal/flow/targets.go`, `internal/flow/targets_test.go`
- Modify: `internal/flow/graph.go`, `internal/flow/compile.go` (schemas, dispatch), `internal/flow/compile_resource.go` (`reference`), `internal/flow/activate.go`, `internal/metadeploy/flow.go`
- Test: `internal/metadeploy/flow_targets_test.go`

**Interfaces:**
- Produces:
  ```go
  type CallParam struct { Name string; Value Operand }
  type CallOutput struct { Name, Target string }
  type SubflowOp struct { Flow string; Inputs []CallParam; Outputs []CallOutput; Auto bool } // no fault connector
  type ActionOp struct { Type, Name string; Inputs []CallParam; Outputs []CallOutput; Auto bool }
  // Node gains Subflow *SubflowOp and Action *ActionOp.
  func (n *Node) Boundary() bool // Record, Subflow or Action is set
  // Graph gains Deferred map[string]bool: references `<Element>.<variable>` to automatic outputs, whose type is known only at run time.
  func CheckTargets(ctx context.Context, tx pgx.Tx, g *Graph, self string, deploying map[string]bool) ([]Reason, error)
  func Activate(ctx context.Context, tx pgx.Tx, apiName string, n int, deploying ...string) (Report, error)
  ```
- Rules:
  - `CheckTargets` gives `invalid-reference` for a target neither stored nor in `deploying` (lower-case names), and `unsupported-option` for a stored target whose active version, or latest when none is active, has a trigger or isn't `AutoLaunchedFlow`. An inactive target passes, and so does any target in `deploying`, whatever it is: validation and apply must agree whatever the order, and Task 4 refuses an unusable child at run time. A flow whose Subflow names itself is `invalid-reference` in `Compile`'s caller, which knows the name: `CheckTargets` takes it as `self string` after `g`. Messages are D71-01a's.
  - `reference` returns a nil type (the existing "unknown" result) for a `Deferred` reference and refuses writing to one. A formula that uses one is refused with `unsupported-option`.
  - `actionCalls`: `actionType` and `actionName` must both be `emailSimple`, else `unsupported-option` "<actionType> actions aren't supported in flows yet".
  - Accepted fields are D71-01a's. An `emailSimple` with none of the recipient inputs is refused with observation 1h's message; unknown input names are accepted and ignored. `emailTemplateId`, `attachmentId`, `attachmentIdCollection`, `senderAddress`, `addThreadingTokenToBody` and `addThreadingTokenToSubject` are `unsupported-option`, as is a literal `senderType` other than `CurrentUser`.
  - The kinds are **not** registered here: Tasks 4 and 6 register `subflows` and `actionCalls` when they can run. Tests register them and clean up with `Unregister`.
- Deploy: `Snapshot` collects the names of every Flow component in the package before validation, as it does `flowDefinitions`. `Snapshot.activation` and `applyFlow` both pass them, so a parent applied before its child doesn't fail the deploy.

- [ ] **Step 1: Write the failing tests:**
  - `TestSubflowCompiled`: inputs, outputs, connectors and `Auto` land on `Node.Subflow`.
  - `TestSubflowAutoOutputReference`: usable in an assignment and a decision; refused in a formula and as an assignment target.
  - `TestEmailActionCompiled`; `TestActionRefusals` (table: `emailAlert`, `chatterPost`, `quickAction`, `submit`, `apex`, each naming its type; each unsupported email input).
  - `TestCallsRefusedBeforeSave`: both kinds.
  - `TestCheckTargets`: missing, in `deploying`, inactive, record-triggered, screen flow.
  - `TestDeployParentAndChildTogether`: names chosen so the parent is applied first; both end active. `TestDeployFlowCycle`: A calls B, B calls A; both end active. A flow that calls itself stays inactive with the cycle message.
- [ ] **Step 2:** `go test ./internal/flow ./internal/metadeploy -run 'Subflow|Action|Calls|Targets|DeployParent|DeployFlowCycle' -count=1` fails.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** Those pass, and so does `go test -p 1 ./internal/flow/... ./internal/metadeploy ./internal/dryrun -count=1`.
- [ ] **Step 5:** Commit `flow: check subflows, Send Email actions and subflow targets`.

### Task 3: Records — outcomes sink

**Files:**
- Create: `internal/records/outcomes.go`, `internal/records/outcomes_test.go`
- Modify: `internal/records/chunk_retry.go`

**Interfaces:**
- Produces:
  ```go
  type FlowFailure struct {
  	DefinitionID, VersionID, FlowName                                       string
  	Version                                                                 int
  	Element, ElementKind, Code, Message, Source, RecordID, RunAs, InterviewGUID string
  	At                                                                      time.Time
  }
  type EmailReservation struct { OutboxID string; Count int; At time.Time }
  type Outcomes struct{ /* unexported */ }
  func WithOutcomes(ctx context.Context, o *Outcomes) context.Context
  // WithTenantTx binds the context's sink to its transaction; savepoints share it (Task 5).
  func (a *Automation) AddFlowFailure(f FlowFailure)          // no-op without a sink
  func (t *Tx) AddFlowFailure(f FlowFailure)                  // no-op without a sink
  func AddEmailReservation(tx pgx.Tx, r EmailReservation)     // no-op without a sink
  func (o *Outcomes) Failures() []FlowFailure
  func (o *Outcomes) Reservations() []EmailReservation

  ```
- **Replay rule.** Each failure stores the unit's current row. `RetryChunk` marks the sink before its first attempt. Before each replay it drops entries made since the mark, except those whose row is in `failed` (that row won't run again). When it returns, the entries it kept take the row the unit had on entry, so an outer chunk judges them by its own rows. Reservations are never dropped: the flush decides by outbox row.

- [ ] **Step 1: Write the failing tests:**
  - `TestOutcomesSurviveRollback`; `TestOutcomesWithoutSink` (no panic).
  - `TestRetryChunkDropsReplayedFailures`: attempt 1 records rows 0 and 1 and fails row 1; attempt 2 records row 0 again; expect exactly one entry each.
  - `TestNestedOutcomesTakeOuterRow`.
- [ ] **Step 2:** `go test ./internal/records -run 'Outcomes|RetryChunkDrops' -count=1` fails.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** Those pass, and so does `go test -p 1 ./internal/records ./internal/bulk -count=1`.
- [ ] **Step 5:** Commit `records: flow outcomes sink that survives replay`.

### Task 4: Subflows at run time

**Files:**
- Create: `internal/flow/run/subflow.go`, `internal/flow/run/subflow_test.go`, `internal/flow/run/budget.go`
- Modify: `internal/flow/run/{run.go,interview.go,expr.go,faults.go,aftersave_run.go,triggered_list.go,register.go}`

**Interfaces:**
- Consumes: `Node.Subflow`, `Node.Boundary`, `Graph.Deferred` (Task 2).
- Produces:
  ```go
  type budget struct { steps int64; bytes int } // runner.budget *budget, shared with child runners
  // runner gains depth int and path string ("" at the top, then "Call_Child > ").
  func (r *runner) element(g group, original map[string]any) // dispatches Record, Subflow, Action
  func (r *runner) subflow(g group)
  // Error gains Element and ElementKind; FlowError gains the same two.
  ```
- Behavior:
  - `step`, `drive`, `Run`'s "pure logic" test and `RunAfterSave` use `Boundary()` and `element` where they use `Record` and `record` today.
  - The child's active version is loaded with `flow.Active` through `a.FlowTx()`, compiled once, and cached on `triggeredFlows` (one transaction and catalog revision). With no active version, the latest runs when the running user has Modify All Data (D71-02a); otherwise the interview fails with `UNKNOWN_EXCEPTION` "The flow <name> has no active version." A missing child fails the same way with D71-01a's message. A child version with a trigger, or of another process type, fails with `UNKNOWN_EXCEPTION` "The flow <name> can't be called as a subflow."
  - The group runs as one child runner: same context, clock, automation and budget, `depth+1`. Its `triggerKey`, when the parent has one, is `<parent key>#<element>/<child>#<version>`, so charge-once still works one record at a time.
  - Child memory returns to the budget when the child ends; steps don't.
  - The child's mode is its own `runInMode`, or the parent's for `DefaultMode`, unless D71-02a differs.
  - Inputs: an unknown name is ignored. A type `CanAssign("Assign", …)` rejects fails that interview only, with `INVALID_INPUT` and observation 1f's message. A null assigned to a single String, Picklist or Multipicklist input becomes `""`. Inputs the parent doesn't assign keep the child's defaults.
  - Outputs: each `CallOutput` the child has is set on the parent; an unknown one is ignored. With `Auto`, every child output is stored under its `Deferred` reference name. `expr.go` reads those names from `i.values`, Null when absent.
  - A child failure fails the parent interview with the child's code and message unchanged. A child that reaches a governor limit ends the parent batch through `r.limit`.
  - `interview.fail` records the element being run. For a child failure it is the path, e.g. `Call_Child > Create_Task`, with the innermost element's kind.

- [ ] **Step 1: Write the failing tests:**
  - `TestSubflowInputsOutputs`, `TestSubflowAutoOutputs`, `TestSubflowDefaults`.
  - `TestSubflowBulkified`: 150 parent interviews, a child with one Get Records; expect 1 query charged and all to succeed.
  - `TestSubflowAfterSaveChargedOnce`: 150 records saved in one chunk; no `LIMIT_EXCEEDED`.
  - `TestSubflowFailure` (observation 2c): 3 interviews write an Account before the call; the second child writes one, then fails. Interviews 1 and 3 commit, none of the second's Accounts exist, its error is the child's, and its `Element` is `Call_Child > Bad`.
  - `TestSubflowInactiveChild` (with and without Modify All Data), `TestSubflowMissingChild`, `TestSubflowTriggeredChild`, `TestSubflowNullText`, `TestSubflowChangedChild` (Review Focus 5).
  - `TestSubflowCycleStops`: A calls B calls A; fails at the nesting limit.
  - `TestSubflowSharesStepBudget`: lower `maxSteps`; a loop in the child ends the call.
- [ ] **Step 2:** `go test -p 1 ./internal/flow/run -run Subflow -count=1` fails.
- [ ] **Step 3:** Implement, and register `subflows`.
- [ ] **Step 4:** Those pass, and so does `go test -p 1 ./internal/flow/... ./internal/dryrun ./internal/metadeploy -count=1`.
- [ ] **Step 5:** Commit `flow/run: subflows as nested batches`.

### Task 5: Run log storage and flush

**Files:**
- Create: `internal/migration/migrations/00NN_flow_calls.sql`, `internal/migration/flow_calls_test.go`, `internal/flow/runlog/runlog.go`, `internal/flow/runlog/runlog_test.go`, `internal/flow/run/failure.go`, `internal/platform/flow_outcomes.go`, `internal/platform/flow_outcomes_test.go`
- Modify: `internal/migration/migrate.go`, `internal/platform/runtime.go` (`withinTx`), `internal/platform/http_flow_actions.go`, `internal/flow/run/{run.go,faults.go,scheduled.go,aftersave.go,beforesave.go}`, `internal/flow/schedule/{paths.go,scheduled.go,worker.go}`

**Interfaces:**
- Consumes: `records.Outcomes` (Task 3); `Error.Element`, `FlowError.Element` (Task 4).
- Produces the whole plan's tables, owned and secured like `sc_flow.scheduled_items`:
  - `sc_flow.interview_failures`: tenant, id, definition_id, version_id, version_number, flow_name, element, element_kind, code, message, source, record_id (nullable), run_as, interview_guid, `email_status` text, failed_at. `source` is `api`, `before-save`, `after-save`, `scheduled-path`, `schedule` or `email-delivery`. Deleting a flow deletes its entries. Index `(tenant_id, failed_at DESC, id)`.
  - `sc_flow.email_outbox`: tenant, id, kind (`action`, `error`), message jsonb (nullable), recipients int, definition_id, version_id, version_number, flow_name, element, element_kind, record_id, run_as, interview_guid, state (`pending`, `sending`, `sent`, `failed`), attempts, due_at, lease_owner, lease_until, last_error, created_at, updated_at. Index `(tenant_id, state, due_at)`.
  - `sc_flow.settings`: tenant primary key, `error_recipients text[]`. Null or empty means the last modifier.
- Also produces:
  ```go
  // package runlog
  func Insert(ctx context.Context, tx pgx.Tx, tenant string, fs []records.FlowFailure, emailStatus map[string]string) error // status by version id
  func Prune(ctx context.Context, tx pgx.Tx, tenant string, now time.Time) error // 30 days, 10,000 rows
  // package run
  type Origin struct { DefinitionID, VersionID, FlowName string; Version int; Source string; RecordIDs []string }
  func Run(ctx context.Context, tx *records.Tx, g *flow.Graph, o Origin, inputs []map[string]json.RawMessage, now time.Time) ([]Result, error)
  func RunScheduled(ctx context.Context, tx *records.Tx, g *flow.Graph, o Origin, recs []map[string]any, now time.Time) ([]Result, error)
  // package platform
  func (s *Store) flushOutcomes(ctx context.Context, tenant string, o *records.Outcomes, cause error)
  ```
- Behavior:
  - `Run` and `RunScheduled` add one failure per failed interview after their replays finish. `afterSave` and `beforeSave` add one when their flow fails with a fault or a limit, not for an infrastructure error. `RecordID` stays empty on a create, whose record never existed.
  - `withinTx`, when it opens the transaction, passes a fresh `Outcomes` to `WithTenantTx`, which binds it to the transaction, and flushes it afterwards in a new transaction, with `context.WithoutCancel` and a 10-second bound. An empty sink opens none. A flush error is logged on the server and never changes the request's result.
  - Failures are dropped when `cause` holds a `*pgconn.PgError`, a context error or code `UNABLE_TO_LOCK_ROW`: the caller retries those or they aren't the flow's fault.
  - The scheduler worker prunes each tenant at most once an hour.

- [ ] **Step 1: Write the failing tests:**
  - `TestFlowCallsMigration`: tables, row-level security, grants.
  - One per transaction owner, each asserting a rolled-back failure is logged with its element and source: `TestFlowFailureLoggedREST`, `…Composite`, `…Collections`, `…Action`, `…Bulk`, `…ScheduledPath`, `…Schedule`.
  - `TestFlowFailureLoggedOncePerRow` (Review Focus 2); `TestHandledFaultNotLogged`; `TestLockRetryNotLogged`.
  - `TestRunLogPrune`: 31-day-old rows, and 10,001 rows down to 10,000 keeping the newest.
- [ ] **Step 2:** `go test -p 1 ./internal/migration ./internal/flow/runlog ./internal/platform -run 'FlowCalls|FlowFailure|HandledFault|LockRetry|RunLog' -count=1` fails.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** Those pass, and so does `go test -p 1 ./internal/flow/... ./internal/bulk ./internal/migration -count=1`.
- [ ] **Step 5:** Commit `flow: log failed interviews outside their transaction`.

### Task 6: The Send Email action

**Files:**
- Create: `internal/records/flow_email.go`, `internal/flow/run/action.go`, `internal/flow/run/action_test.go`, `internal/platform/flow_email.go`, `internal/platform/flow_email_test.go`, `internal/platform/side_pool.go`
- Modify: `internal/platform/{store.go,runtime.go,bulk_worker.go,scheduler_worker.go,flow_outcomes.go}`, `cmd/salescompel/{serve.go,bulk.go}`, `internal/flow/run/{run.go,register.go}`

**Interfaces:**
- Consumes: `Node.Action` (Task 2), `AddEmailReservation` (Task 3), `sc_flow.email_outbox` (Task 5), Plan 52's `parseEmailInput`, `reserveEmails`, `refundEmails`, `emailMessage` and `logEmail`, unchanged.
- Produces:
  ```go
  // package records
  type FlowEmail struct { Inputs map[string]json.RawMessage; Failure FlowFailure /* flow, version, element, record: identifies the row */ }
  type FlowEmailer interface {
  	// QueueFlowEmail checks, reserves, logs and queues one message in tx. user's
  	// permission is checked; writer saves the log. A refusal is an *APIError.
  	QueueFlowEmail(ctx context.Context, tx pgx.Tx, user, writer Principal, m FlowEmail, now time.Time) error
  }
  func WithFlowEmailer(ctx context.Context, e FlowEmailer) context.Context
  func (a *Automation) QueueEmail(ctx context.Context, mode SaveMode, m FlowEmail, now time.Time) error
  // package platform
  func (s *Store) SetMailer(m mail.Sender) // nil means mail.Disabled
  func (s *Store) side(ctx context.Context) (*Store, error) // bound to the 2-connection pool, opened on first use
  ```
- Behavior:
  - `Automation.QueueEmail` enters the unit's save depth (as `writeRow` does) and runs the emailer in a savepoint, so a refused message leaves nothing behind. No emailer on the context is Plan 52's "not turned on" error.
  - Order inside the emailer: transport on, permission (per D71-03a), `parseEmailInput`, message, reservation on the side pool, `AddEmailReservation`, log rows, outbox insert. `*actionError` becomes `*APIError{Status: 400}` with the same code and message. More than 150 recipients over To, CC and BCC together is refused with Plan 52's recipient message (D71-03a).
  - The Message-ID is fixed when the row is queued.
  - The flow element handles one message per interview; a refusal is `r.fault` for that interview. Outputs follow D71-03a.
  - **Replays (R11).** When `RetryChunk` rolls an attempt back, the reservations made in that attempt leave the sink's list and become credit, per UTC day. A message takes credit of its own day first and reserves only the rest; its `EmailReservation.Count` is still its full recipient count. If the rest is refused, the credit it took goes back.
  - `flushOutcomes` refunds each reservation whose `OutboxID` has no row, and all leftover credit, whatever `cause` is.
  - `serve` calls `SetMailer` on the request store and both worker stores; `salescompel bulk worker` reads the same environment with `emailFromEnv`.

- [ ] **Step 1: Write the failing tests:**
  - `TestFlowEmailQueuedWithSave`: one outbox row after commit, `used` is the recipient count, and the mail sink is still empty.
  - `TestFlowEmailRolledBack`: Send Email, then a failing Create Records; no row, no log rows, `used` back to its start. Cover a rolled-back save and a replayed partial success.
  - `TestFlowEmailRefundSkipsSent`: the row is marked `sent` before the flush; nothing is refunded.
  - `TestFlowEmailFaults`: transport off, no permission, bad address, no recipients; each takes the fault path with Plan 52's message.
  - `TestFlowEmailAllowanceExhausted` (Review Focus 4): allowance 3, five interviews; three rows, two faults, `used` is 3. Run it with a fault connector, without one (the two refusals replay the batch), and with a later unhandled failure that replays it.
  - `TestFlowEmailLogged`: the EmailMessage and completed Task. `TestFlowEmailLogRecursionStops` (Review Focus 1).
  - `TestFlowEmailOnOneConnection`: a store whose main pool has one connection completes.
- [ ] **Step 2:** `go test -p 1 ./internal/flow/run ./internal/platform -run FlowEmail -count=1` fails.
- [ ] **Step 3:** Implement, and register `actionCalls`.
- [ ] **Step 4:** Those pass, and so does `go test -p 1 ./internal/platform ./cmd/salescompel -run 'Email|Flow|Serve|Bulk' -count=1`.
- [ ] **Step 5:** Commit `flow: Send Email queues mail with its transaction`.

### Task 7: The mail worker

**Files:**
- Create: `internal/mail/outbox/worker.go`, `internal/mail/outbox/worker_test.go`, `internal/platform/mail_worker.go`
- Modify: `cmd/salescompel/serve.go` and its flag tests, `docs/deployment.md`

**Interfaces:**
- Consumes: `sc_flow.email_outbox`, `runlog.Insert` (Task 5).
- Produces:
  ```go
  type Worker struct { Pool *pgxpool.Pool; Sender mail.Sender; Name string; Lease, Poll time.Duration; Now func() time.Time; TenantScope string }
  func (w *Worker) Run(ctx context.Context) error
  func (w *Worker) RunOnce(ctx context.Context) (bool, error)
  // package platform
  func OpenMailWorker(ctx context.Context, recordsURL string, n int, m mail.Sender) (*Store, error)
  func (s *Store) RunMailWorkers(ctx context.Context, n int) error
  ```
- Behavior:
  - `--mail-workers`, default 1; 0 turns them off, and they don't start when email is off. Size `serve`'s worker result channel for a third pool.
  - Claim one row at a time with `FOR UPDATE SKIP LOCKED`, tenant by tenant with rotation and a panic guard, as `schedule.Worker` does. No transaction is open while sending. Each send is bounded to half the lease (default lease 2 minutes).
  - Marking a row requires still holding its lease.
  - Success: state `sent`, `message` cleared. A final failure clears `message` too. Failure: `attempts+1` and retry after 1, 5, 15 and 40 minutes; the fifth failure is `failed`.
  - A failed `action` row adds a run log entry with source `email-delivery`, code `UNKNOWN_EXCEPTION` and message "The email could not be sent: " plus `mail.Category`. It queues no error email. A failed `error` row is only logged on the server.
  - An expired lease counts as an attempt and is sent again with the stored Message-ID.
  - `sent` rows older than 24 hours and `failed` rows older than 30 days are deleted, at most once an hour per tenant.

- [ ] **Step 1: Write the failing tests** (injected clock, `mailtest` sink): `TestOutboxSends`, `TestOutboxIgnoresUncommitted`, `TestOutboxTwoWorkersSendOnce`, `TestOutboxRetriesThenFails` (each due time, then the run log entry), `TestOutboxReclaimKeepsMessageID` (Review Focus 3), `TestOutboxPrune`, `TestOutboxTenantRotation` (one tenant's failing mail doesn't starve another's), `TestServeMailWorkersFlag`.
- [ ] **Step 2:** `go test -p 1 ./internal/mail/outbox ./cmd/salescompel -run 'Outbox|MailWorkers' -count=1` fails.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** Those pass, and so does `go test -p 1 ./internal/mail/... ./cmd/salescompel -count=1`.
- [ ] **Step 5:** Commit `mail: leased outbox worker in serve`.

### Task 8: Error emails and the Go API

**Files:**
- Create: `internal/platform/flow_error_email.go`, `internal/platform/flow_error_email_test.go`, `internal/platform/http_flow_failures.go`, `internal/platform/http_flow_failures_test.go`
- Modify: `internal/platform/flow_outcomes.go`, `internal/platform/http.go`, `internal/mail/smtp.go` (`func (s *SMTP) EnvelopeFrom() string`), `api/candidate-openapi.yaml`, `compat/clients/node/src/candidate-openapi-flows.ts`

**Interfaces:**
- Consumes: `flushOutcomes`, `sc_flow.settings`, `sc_flow.email_outbox`.
- Produces, all needing Modify All Data:
  - `GET candidate/flowFailures?flow=<api name>&before=<id>` → `{items: [{id, flow, version, element, elementKind, code, message, source, recordId, runAs, runAsName, interviewGuid, emailStatus, failedAt}], more: bool}`, newest first, 100 a page. An unknown `flow` gives an empty list: its entries may outlive a rename.
  - `DELETE candidate/flowFailures/{id}` → 204, or 404.
  - `GET` and `PUT candidate/flowErrorEmail` → `{recipients: string[]}`. Empty means the last modifier. At most 20 bare addresses, else 400 `INVALID_INPUT`.
- Behavior:
  - The flush groups failures by version and queues one `error` row each, in the same transaction as the log rows, under an advisory lock per version. `email_status` is `queued`, `off` (no transport), `no-recipient` or `capped`. `email-delivery` entries never queue one.
  - Recipient: the configured addresses, else the email of the active user `deployed_by` names. From: `EnvelopeFrom()` when set, else that user's address; the name is "SalesCompel flow errors".
  - Subject and body follow D71-06a. Without one, the subject is `Error in flow <name>` and the plain-text body gives flow, version, then per failure: time, element, error, record, user. At most 50 failures, then "and N more; see Setup".

- [ ] **Step 1: Write the failing tests:**
  - `TestFlowErrorEmailRecipients`: last modifier, configured list, inactive or unknown deployer.
  - `TestFlowErrorEmailGroupsAndCaps`: 200 failures in one flush queue one email; the 11th flush within the hour is `capped` and still logged; a clock an hour later queues again.
  - `TestFlowErrorEmailNotCharged`; `TestFlowErrorEmailOff`.
  - `TestFlowErrorEmailHeaderInjection`: a flow label or error with line breaks can't add a header.
  - `TestFlowFailuresList`: order, flow filter, paging. `TestFlowFailuresAccess`: 403 without Modify All Data; another tenant's entry is 404. `TestFlowErrorEmailSetting`: round trip and each refusal.
- [ ] **Step 2:** `go test -p 1 ./internal/platform -run 'FlowErrorEmail|FlowFailures' -count=1` fails.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** Those pass, and so does `go test -p 1 ./api ./internal/mail/... -count=1` and the OpenAPI tests in `./internal/platform` (`-run OpenAPI`).
- [ ] **Step 5:** Commit `platform: flow error emails and the failed interview API`.

### Task 9: Setup page

**Files:**
- Create: `web/src/setup/FlowFailures.vue`, `web/src/setup/flow-failures.ts`, `web/src/setup/flow-failures-api.ts`, `web/test/flow-failures.test.ts`
- Modify: `web/src/app/routes.ts`, `web/src/app/modal-layers.ts`, `web/src/router.ts`, `web/src/setup/{SetupHome.vue,FlowDetail.vue}`, `locales/messages/*.json` (all five)

**Interfaces:**
- Consumes: Task 8's endpoints.
- Produces: `/setup/flow-failures` (with `?flow=`) and `/setup/flow-failures/:id` as a detail modal; `class FlowFailuresState { load(flow?), more(), remove(id), loadRecipients(), saveRecipients(list) }`, shaped like `FlowScheduledState`.

```text
Failed flow interviews                    Flow [ All flows      v ]
Error emails go to: the user who last deployed the flow   [Change]
Time              Flow          Element                  Error
Dec 18, 11:30     Case_Notify   Call_Child > Send_Mail   0 recipients   [Delete]
[Show more]
```

- Opening a row shows every field, including whether an error email was sent and why not. Messages render as text, never HTML. Delete confirms in an `AppModal`, as `FlowScheduled.vue` does. "Change" opens a modal with two choices: the last modifier, or a list of addresses.
- `FlowDetail.vue` links to the list filtered to its flow.

- [ ] **Step 1: Write the failing tests** in `web/test/flow-failures.test.ts`: the state loads, pages and filters; a stale response is ignored; delete removes the row, and a failure keeps it with an error; each `emailStatus` and `source` has a label in every catalog; a message holding `<b>` shows as text; the recipients form sends `[]` for the last modifier.
- [ ] **Step 2:** `npm --prefix web test` fails on the new file.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** `npm --prefix web test` and `npm --prefix web run build` pass.
- [ ] **Step 5:** Commit `web: failed flow interviews in Setup`.

### Task 10: Acceptance, docs, close-out

**Files:**
- Create: `compat/fixtures/plan-71/acceptance/{P71_Parent,P71_Child,P71_Failing}.flow-meta.xml`, `compat/clients/node/src/candidate-subflow-steps.ts`
- Modify: `compat/clients/node/src/candidate-flow-steps.ts` and the two tests that list its steps (`candidate-flow-steps.test.ts`, `candidate-acceptance-contract.test.ts`), `web/test/flows.spec.ts`, `docs/compatibility.md`, `docs/compat/{plan-52-activity-email,plan-69-after-save-flows,plan-70-scheduled-flows}.md` (gaps this plan closes, e.g. G70-07), `docs/deployment.md`, `docs/paths/README.md`, `openspec/changes/plan-71-subflows-actions/tasks.md`

- [ ] **Step 1:** Add acceptance steps `flows/subflow-email` (a create runs a parent whose child sends mail, and the lab's mail sink receives it within a deadline only a hang reaches) and `flows/failure-log` (a failing flow refuses the save and leaves an entry naming its element). Both clean up as `flowScheduledPath` does.
- [ ] **Step 2:** Add a Playwright case: an admin opens Failed flow interviews from Setup, opens an entry and deletes it, with the axe check the other Setup specs use.
- [ ] **Step 3:** Update the docs above. State in `docs/compatibility.md` which core actions are refused, and that flow mail needs a running mail worker.
- [ ] **Step 4:** Run the local checks in Global Constraints. All pass.
- [ ] **Step 5:** Commit `plan-71: acceptance, compatibility and close-out`. After the final review, renumber the migration if `main` moved, run `scripts/check-migrations.sh`, push, and open the pull request with `Closes #119` and the `full-ci` label: the plan changes the save transaction every write uses.
