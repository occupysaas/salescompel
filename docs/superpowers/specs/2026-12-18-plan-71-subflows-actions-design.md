# Plan 71 — Subflows, core actions and flow errors: design

Issue: [#119](https://github.com/occupysaas/salescompel/issues/119).
Brief: [docs/paths/plan-71-subflows-actions.md](../../paths/plan-71-subflows-actions.md).
Builds on Plan 52 (outbound email), Plan 67 (flow runtime and its batched
runner), Plan 69 (after-save flows) and Plan 70 (scheduled flows and the
leased-worker pattern).

## Intent

Real flows call other flows and send email, and when a flow fails, an admin
needs to know which flow, which element and why. Today every flow that has a
Subflow or Action element is refused at activation, so an org that moves
here can't activate many flows that otherwise pass the check. This plan
makes the common ones run, and makes failures visible in the app and by
email, as Salesforce does.

## Goals

- **Subflows.** A Subflow element runs another autolaunched flow's active
  version with input and output variables, in after-save, scheduled-path,
  schedule-triggered and API-invoked flows.
- **Send Email.** The core action `emailSimple` (Send Email) runs in the
  same flows. Its mail goes out only if the transaction that ran it
  commits.
- **Flow error emails.** An unhandled failure sends an error email to the
  flow version's last modifier, or to the addresses an org setting lists,
  as Salesforce's "Send Process or Flow Error Email to" setting does.
- **Run log.** Setup shows failed interviews: flow, version, the element
  that failed, the error, the record, the user and the time. An admin can
  delete entries.
- The dry run stops reporting these flows as inactive once the checker
  accepts them (Plan 69's D69-06 does this automatically).

## Scope of core actions (maintainer, 2026-12-18)

Subflows and Send Email run. Every other action type (email alerts, Chatter
posts, custom notifications, quick actions such as create task, approval
submits, Apex, external services) stays refused at activation with
`unsupported-option`, so the flow is stored but not run. Each refusal is
listed as a gap in the compat record. Email alerts need Workflow email
alerts (Plan 73) and email templates (Plan 79); quick actions, Chatter and
custom notifications don't exist in SalesCompel yet.

## Non-goals

- Action types other than `emailSimple`, as above.
- Subflows and actions in before-save flows. Salesforce refuses them at
  deploy (Plan 68, observation 1a), and the checker keeps refusing them.
- Screen flows as subflows (Plan 72).
- Paused and waiting interviews, and resuming a failed one.
- A public API for the run log. Salesforce shows failed interviews in Setup;
  the endpoint behind the app's page is SalesCompel's own.
- Salesforce's full error-email trace ("How the Interview Started" with
  every element's values). The email here names the flow, version,
  element, error, user, record and time; the rest is a gap.

## Anti-goals

- Mail sent for a save or an interview that rolled back.
- A failure that rolls back its transaction also erasing the record of the
  failure.
- A bulk load of 10,000 rows that all fail flooding an inbox with 10,000
  error emails.
- A batch of interviews that bulkifies in Salesforce failing here with
  `LIMIT_EXCEEDED` because subflows run one interview at a time.
- A subflow cycle (A calls B calls A) hanging the request or exhausting
  memory.

## Constraints

- Clean room (CLEAN_ROOM.md): behavior from documentation and observation,
  never from Salesforce or CLI source.
- `internal/records` must not import `internal/flow` or
  `internal/platform`. Flow reaches records through the `records.Automation`
  seam, as Plan 70's `QueueScheduled` does.
- No source file over 500 lines; focused local tests; acceptance in CI. No
  wall-clock limits in tests unless `TIMING_TESTS=1`; workers take an
  injected clock.
- New migrations take their number at merge (CONTRIBUTING.md).
- The reference trial org expires 2027-01-03 and allows five
  AutoLaunchedFlow definitions, all holding Plan 65–70 probes. New probes go
  in as new versions of those definitions. Error emails go to the org
  user's mailbox; if Task 1 can't read it, the email's content follows the
  documentation and the gap is logged.

## Approaches

### Subflows

- **A. Nested batch on the same runner (chosen).** When a group of
  interviews reaches a Subflow element, the runner starts one child
  interview per parent and runs the child graph to completion as one batch,
  sharing the parent's transaction, automation unit, governor limits, step
  budget and memory cap. Child outputs are copied back into each parent.
  Get Records in the child counts one query per group, as in the parent.
- **B. Splice the child into the parent at activation.** Simple to run, but
  wrong: a subflow runs the child's active version at run time, so
  activating a new child version must change what the parent does. Rejected.
- **C. One child run per parent interview.** Simple, but it breaks
  bulkification and gives false limit failures for batches that pass in
  Salesforce. Rejected.

### Send Email

- **A. Outbox table and leased sender worker (chosen).** The action writes
  the message to an outbox row inside the running transaction. A sender
  worker in `serve`, built like Plan 70's scheduler workers, sends
  committed rows. A rollback (including a partial-success attempt that is
  replayed) removes the row, and the failure sink refunds the allowance
  reservation (D71-03).
- **B. Collect in memory, send after commit.** No table, but a crash between
  commit and send loses the mail silently, and every entry point that owns a
  transaction (REST, Composite, Bulk workers, scheduler) has to remember to
  flush. Rejected.
- **C. Call `Store.SendEmail` from the action.** The brief's suggested seam,
  but it opens its own transaction and sends before the caller commits, so
  mail goes out for saves that roll back. Rejected. Its checks (transport
  on, permission, allowance) are reused; its send path is not.

### Failure log and error emails

- **A. Write in a separate transaction after the work ends (chosen).** The
  runner records each unhandled failure in a sink carried on the context,
  which survives rollback. When the transaction that ran the flow commits
  or rolls back, its owner writes the sink's entries in a new transaction:
  one log row per failure, and the error emails queued in the outbox.
- **B. Write in the same transaction.** Lost whenever the failure rolls the
  transaction back, which is the common case. Rejected.
- **C. Server log only.** Admins can't see it. Rejected.

## Decisions

### D71-01 Activation

- The checker accepts `subflows` with `flowName`, `inputAssignments`
  (`name`, `value`), `outputAssignments` (`name`, `assignToReference`),
  `storeOutputAutomatically`, a connector and a fault connector.
  - The target must be an AutoLaunchedFlow with no trigger.
  - **Deploys that carry parent and child together** (*my call*). Orgs
    deploy all their flows at once, so activation never depends on another
    flow being active first. Activation refuses a target only when no
    definition of that name exists, either already stored or in the same
    deploy, or when the stored target is a triggered or screen flow. An
    inactive target, and input or output names or types that don't match
    the target's active version, fail the element at run time with the
    message Task 1 records. Cycles (A calls B calls A) therefore deploy and
    activate, and fail at run time through the depth limit (D71-02).
  - Deactivating or changing a child that active parents call is never
    refused. The parents fail at run time, and the run log shows it.
  - If Task 1 shows Salesforce refuses more at deploy, the compat record
    lists it as a gap instead of refusing it here.
- The checker accepts `actionCalls` with `actionType` `emailSimple`,
  `actionName` `emailSimple`, `inputParameters` and `outputParameters`, a
  connector and a fault connector. The inputs are those Task 1 lists
  (expected: `emailAddresses`, `emailAddressesArray`, `recipientId`,
  `emailSubject`, `emailBody`, `sendRichBody`, `senderType`,
  `senderAddress`, `relatedRecordId`, `logEmailOnSend`, `useLineBreaks`).
  An input this plan can't honor is refused with `unsupported-option`.
- Any other `actionType` is refused with `unsupported-option`, naming the
  type. Before-save flows keep Plan 68's refusals and messages.

### D71-02 Subflows at run time

- The child's active version is loaded and compiled at the moment the group
  reaches the element (*my call*: cached per call of `run.Run`). If it no
  longer compiles, or no version is active, the element faults with the
  message Task 1 records.
- **Inputs.** Each input assignment's value is computed in the parent and
  checked as Plan 67 checks API inputs (D67-09b). A bad value faults the
  element for that interview only.
- **Outputs.** Output assignments copy child outputs into parent variables.
  With `storeOutputAutomatically`, the parent gets one value per child
  output under the element's name, as Task 1 shows Salesforce does.
- **Faults.** A child's unhandled failure becomes the Subflow element's
  fault in the parent: the parent's fault connector runs with
  `$Flow.FaultMessage` set as Task 1 records, or the parent fails with
  that error. The child's writes follow Plan 67's rule for a faulted
  element (D67-08, confirmed as D67-08a): the parent keeps the writes it
  made before the Subflow element, and the failed element's own changes,
  which are everything the child wrote including any outbox rows it
  queued, are not kept. So each child interview of the nested batch needs
  a savepoint of its own (or an equivalent the builder picks) so that
  one child's failure undoes only that child's writes. Task 1 confirms the
  rule for subflows; if Salesforce keeps the child's writes, the decision
  changes in the compat record before the code tasks start.
- **Depth.** Nesting deeper than the limit Task 1 or the documentation
  gives fails the interview with Salesforce's message; a cycle reaches the
  limit and fails, never hangs. If no limit is found, 25 (*my call*).
- **Running mode.** The child runs in its own `runInMode` when Task 1 shows
  Salesforce does; otherwise in the parent's.

### D71-03 Send Email at run time

- **Recipients and message.** Built from the inputs as Plan 52's
  `emailSimple` builds them (`email_inputs.go`), reused rather than copied.
  The sender is the running user, or the org-wide address when
  `senderType` asks for one and SalesCompel has it; otherwise the input is
  refused at activation.
- **Checks.** Transport on, Send Email permission for the running user (or
  the rule Task 1 finds for system context) and recipient count, checked in
  the running transaction. A failed check faults the element with Plan 52's
  error.
- **Allowance** (*my call*). The daily allowance is reserved with Plan 52's
  counter in its own short transaction, as `reserveEmails` does today, so
  the tenant's counter row is never locked for the length of a save or a
  Bulk chunk. If the running transaction rolls back, the failure sink's
  flush (D71-04) refunds the reservation. A crash between the reservation
  and the refund leaves the allowance over-charged for that day, which
  errs on the safe side and is logged as a gap.
- **Where the code lives** (*my call*). `records` and `flow` can't import
  `platform`, and Plan 52's message building, allowance counter and
  `logEmail` live there. Instead of moving shipped Plan 52 code,
  `records` defines a small email interface (build and check a message,
  reserve, refund, log), and `platform` installs its implementation on the
  automation unit when it opens one, as it already supplies the principal.
  The flow action calls that interface, and the implementation reuses
  `email_inputs.go`, `email_usage.go` and `email_log.go` unchanged.
- **Queueing.** `records.Automation` gets a `QueueEmail` writer, keyed by
  plain values, that inserts the outbox row through the save's unit. With
  `logEmailOnSend`, the `EmailMessage` and completed Task are written in the
  same transaction, as Plan 52 does. If the send later fails for good, those
  rows stay as written. The worker doesn't edit records; the failure
  appears in the run log, and the mismatch is a gap.
- **Plan 52's REST `emailSimple`** keeps its synchronous send, unchanged.
  Only flow actions and error emails use the outbox.
- **Sending.** Sender workers in `serve` (a `--mail-workers` flag, default
  1; 0 turns them off) claim committed rows with `FOR UPDATE SKIP LOCKED`
  and a lease, tenant by tenant with rotation, and send through
  `mail.Sender`. A transport error retries with backoff a bounded number of
  times (*my call*: 5 attempts over about an hour), then the row is marked
  failed. The daily allowance stays charged, as Plan 52 keeps it charged
  once a send was attempted. Sent rows are deleted; failed rows are kept for
  the run log page.
- **Outputs.** The action's outputs (Task 1 lists them) are set when the row
  is queued. A send that later fails doesn't change them; the failure
  appears in the run log instead (gap: Salesforce sends in the transaction's
  commit and its failures can surface differently; Task 1 notes what it
  can).

### D71-04 Failure sink

- `run` records every unhandled interview failure on a sink carried in the
  context: tenant, flow definition and version, flow API name, the element
  (API name and kind), error code and message, how the flow started
  (API, after-save, scheduled path, schedule), record id when there is one,
  running user, interview GUID and time.
- Entries from a partial-success attempt that is replayed are kept once per
  interview (the final attempt's failure wins).
- The sink also carries the Send Email allowance reservations made in the
  transaction, so the flush refunds those whose outbox rows rolled back.
- Each owner of a transaction that can run flows flushes the sink after its
  commit or rollback, in a new transaction under the same tenant: REST and
  Composite record writes, the actions endpoint, Bulk workers, the scheduler
  workers. The builder lists the entry points; a test per entry point proves
  a rolled-back failure is logged.
- Plan 70's scheduled-item failures also go to the run log. Its own pending
  and failed list stays.

### D71-05 Run log

- A new table holds the entries (*my call*: `sc_flow.interview_failures`),
  with row-level security by tenant like `sc_flow.scheduled_items`.
- Retention (*my call*): 30 days, and at most 10,000 rows per tenant,
  oldest first. The scheduler worker prunes on its turn.
- Setup gets a "Failed flow interviews" page listing entries newest first,
  filterable by flow, with the detail of one entry and delete. The flow's
  detail page links to it filtered to that flow. It follows docs/ui-ux.md.
- **Access** (*my call*). The page's endpoint sits under the existing
  `candidate/flows` routes and needs Modify All Data, as the flows page and
  Plan 70's scheduled list do. Entries aren't filtered by record sharing:
  only admins see them, as Salesforce shows failed interviews in Setup.

### D71-06 Error emails

- **Recipient.** An org setting, beside Plan 52's email settings, with two
  choices: the version's last modifier (`deployed_by`, the default) or a
  list of addresses. Salesforce's second choice is "Apex exception email
  recipients", which SalesCompel doesn't have; the address list stands in
  for it.
- **From address** (*my call*). Error emails have no running user. They come
  from `SALESCOMPEL_SMTP_ENVELOPE_FROM` when the deployment sets it,
  otherwise from the `deployed_by` user's address, with the display name
  "SalesCompel flow errors". If neither is set, the error email isn't
  queued and the run log entry says so. Send Email actions in scheduled
  and schedule-triggered flows come from the run-as user, which Plan 70
  sets to the deploying user.
- **Queueing.** The sink's flush queues error emails in the outbox, in the
  same new transaction as the log rows. They don't count toward the daily
  allowance (*my call*, unless Task 1 or the documentation says they do),
  and they don't need the Send Email permission.
- **Volume.** Task 1 observes how many emails Salesforce sends when a batch
  of interviews fails. Here, failures of one flow version in one flush go
  in one email listing them (*my call*), and each flow version sends at
  most 10 error emails per hour per tenant (*my call*); failures past that
  are still logged.
- **No transport.** With email off, error emails aren't queued; the run log
  still has the entries.

## Task 1: observation (before the code tasks)

Against the reference org, with probe flows in `compat/fixtures/plan-71/`:

1. **Subflow activation.** A missing target, an inactive target, a
   record-triggered target, input and output names that don't exist,
   mismatched types, a cycle. Which are refused at deploy or activation,
   with what messages?
2. **Subflow run.** Inputs and outputs, `storeOutputAutomatically`, a child
   with Get Records run for many parent interviews (limits shared and
   bulkified?), a child fault with and without a parent fault connector
   (the parent's `$Flow.FaultMessage`), the nesting limit, and the child's
   running mode.
3. **Send Email.** Its inputs and outputs (from the action's describe and a
   run), bad and missing addresses, rich body, `logEmailOnSend`, whether
   it counts toward the single-email allowance, and whether mail is sent
   when the transaction later fails (a Send Email before a failing Create
   Records).
4. **Error emails.** Who receives them with each setting, how many arrive
   for a batch of failing interviews, whether an API-invoked flow sends
   one, and their subject and body if the mailbox can be read.
5. **Failed interview list.** What Setup shows for failed interviews,
   noted only as a guide for the app.

Results go to `docs/compat/plan-71-subflows-actions.md`. A result that
contradicts a decision above changes the decision there, citing the
observation, and the controller rules on it before the code tasks start.

## Testing

- Checker unit tests for subflows, `emailSimple`, refused action types, and
  before-save refusals.
- Runner tests: inputs and outputs, shared limits across parent and child,
  child faults with and without a parent fault path, depth and cycles.
- Database tests: outbox row written in the save and gone after rollback
  and after a replayed partial-success attempt; allowance refunded with it;
  `logEmailOnSend` rows.
- Worker tests with an injected clock and the `mailtest` sink: claim,
  lease, reclaim, retry and failure, two workers never sending one row.
- Sink tests per entry point: a failure that rolls back its transaction is
  logged and its error email queued; the volume cap.
- Platform tests for the run log endpoint and delete; a web test for the
  Setup page.
- An acceptance step in the compat lab: an after-save flow calls a subflow
  that sends email, and the mail sink receives it; a failing flow leaves a
  run log entry.

## Left to the builder

- Package placement for the sender worker (`internal/mail` or beside the
  scheduler worker) and the outbox table's schema.
- How the sink is threaded through each transaction owner.
- Error-email wording, within D71-06.
- Retry backoff details and the reclaim limit.
