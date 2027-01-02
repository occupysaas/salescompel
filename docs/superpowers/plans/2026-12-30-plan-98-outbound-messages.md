# Plan 98 — Outbound messages: implementation plan

> **For agentic workers:** implement task by task; steps use checkbox (`- [ ]`) syntax for tracking. Each task ends in one signed-off commit.

**Goal:**
- **Metadata.** `WorkflowOutboundMessage` deploys, retrieves and deletes as today, and its fields are now read and checked. Each message has a WSDL for the receiving endpoint.
- **Queue.** A workflow rule (immediate or time-dependent) and an after-save record-triggered flow queue a message in the save's transaction, so nothing leaves for work that rolled back.
- **Delivery.** A worker sends SOAP notifications, up to 100 per message, reads the acknowledgment, and retries for 24 hours.
- **Setup.** One page lists the messages and the queued and failed deliveries, with Retry, Delete and a switch that stops a message from sending.

**Architecture:**
- **`internal/workflow`**: an `OutboundMessage` type, parsed from the stored `source`, so rows stored before this plan need no rewrite.
- **`internal/outbound`** (new): the SOAP writer, the acknowledgment reader, the retry schedule and the WSDL (no database), then the queue's SQL and the worker.
- **`internal/records`**: queues deliveries for workflow actions and for flows.
- **`internal/flow`**: compiles and runs the `outboundMessage` action.
- **`internal/metadeploy`**, **`internal/dryrun`**: checks, warnings and dry-run items.
- **`internal/platform`**: worker store, Setup endpoints, WSDL download. **Web:** one Setup page.
- HTTP goes through Plan 104's `callout.Client`: its address rule, limits, no redirects and no proxy apply unchanged.

**Tech Stack:** Go (`go.mod`), PostgreSQL 17, pgx v5, Vue 3 + TypeScript (`web/`), the Node acceptance client. No new dependency: `encoding/xml` and `net/http` from the standard library.

**Record:** `docs/compat/plan-98-outbound-messages.md` (Task 1) ·
**Brief:** [plan-98-outbound-messages.md](../../paths/plan-98-outbound-messages.md) ·
**Issue:** [#194](https://github.com/occupysaas/salescompel/issues/194) · **Builds on:** Plan 73 (Workflow Rules), Plan 69 (after-save flows), Plan 71 (the email outbox), Plan 104 (callout runtime). A Short plan: no separate spec.

## Sources (no authorized org)

Nothing here is `observed`. All pages were read in a browser on 2026-12-30.

| ID | Page | What it says, in our words |
|---|---|---|
| S1 | [Understanding Notifications](https://developer.salesforce.com/docs/platform/api/guide/sforce-api-om-outboundmessaging-notifications.html) | Up to 100 notifications per SOAP message. The latest data is sent, not the data at the time of the change. Queued and sent by a background process. Kept until sent or 24 hours old. The retry interval grows exponentially, to at most 2 hours. Order isn't kept, and a message can arrive more than once. |
| S2 | [Outbound Messaging WSDL](https://developer.salesforce.com/docs/platform/api/guide/sforce-api-om-outboundmessaging-wsdl.html) | Namespace `http://soap.sforce.com/2005/09/outbound`, qualified. `notifications`: `OrganizationId`, `ActionId`, `SessionId` (nillable), `EnterpriseUrl`, `PartnerUrl`, `Notification` (at most 100). A notification: `Id`, `sObject` of the object's type in `urn:sobject.enterprise.soap.sforce.com`. `notificationsResponse`: `Ack` (boolean); one `Ack` answers every notification of the message. |
| S3 | [Building a Listener](https://developer.salesforce.com/docs/platform/api/guide/sforce-api-om-outboundmessaging-listener.html) | Ports 80 (http), 443 (https) and 1024 and up. The certificate must be valid and match the host. The user whose updates come from the listener shouldn't have the permission Send Outbound Messages, or messages can loop. |
| S4 | [Setting Up Outbound Messaging](https://developer.salesforce.com/docs/platform/api/guide/sforce-api-om-outboundmessaging-setting-up.html) | The "User to send as" controls which data is visible. The API version is the one at creation. The profile permission Send Outbound Messages, when off, stops a user's changes from sending any. The status page shows attempts; Retry sets the next attempt to now; Del removes the message from the queue. |
| S5 | [Considerations for Security](https://developer.salesforce.com/docs/platform/api/guide/sforce-api-om-outboundmessaging-security.html) | The receiver checks the organization id. Certificates are checked. |
| S6 | [Metadata API, Workflow](https://developer.salesforce.com/docs/platform/api-metadata/references/meta-types/metadata-workflow.html) | `WorkflowOutboundMessage`: `apiVersion`, `endpointUrl`, `includeSessionId`, `integrationUser`, `name`, `protected` required; `description`, `fields`, `useDeadLetterQueue` optional. `apiVersion` is a double, 8.0 or 18.0 and later. The example lists `Id` among the fields and an `http://` endpoint. |
| S7 | Help, [Considerations for Outbound Messages](https://help.salesforce.com/s/articleView?id=platform.workflow_om_considerations.htm&type=5) | Timeout 60 seconds. A record deleted before delivery gives a notification without data. |
| S8 | Help, [Track the Delivery Status](https://help.salesforce.com/s/articleView?id=platform.workflow_tracking_outbound_message_delivery_status.htm&type=5) | Needs Modify All Data. Lists of waiting, oldest and failed messages; the failed ones only for messages set to keep them. Retry on a failed one gives it another 24 hours. |
| S9 | Help, [Outbound Message Actions](https://help.salesforce.com/s/articleView?id=platform.workflow_managing_outbound_messages.htm&type=5) | Used by flows, workflow rules, approval and entitlement processes. Names are unique per object. |
| S10 | Release notes, Winter '22, [record-triggered flows](https://help.salesforce.com/s/articleView?id=release-notes.rn_automate_flow_builder_outbound_message.htm&type=5&release=234) | An action of record-triggered flows that run after the save. The message is of the triggering object. No input: the record's id is passed implicitly. |
| S11 | Release notes, Spring '26, [session IDs](https://help.salesforce.com/s/articleView?id=release-notes.rn_api_session_id_outbound_messages.htm&release=260&type=5) | Since the week of 2026-02-23 no session id is sent and `IncludeSessionId` counts as false. |

**Not documented on a page we could read**, so `assumed`: the HTTP headers, how an empty field is written, which answers besides a true `Ack` count as failed, the first retry interval, the WSDL's service, port and binding names, the flow's `actionType` and `actionName` text, an inactive or missing "User to send as", field types that can't be sent, the id prefixes, what a notification's own `Id` is, the form of `EnterpriseUrl` and `PartnerUrl`, the flow's scheduled and asynchronous paths, an `SObjectRowId` input, that any whole API version deploys, that a file without `includeSessionId` or `protected` does, that an empty `SessionId` is written as `xsi:nil`, the `xsi:type` `sf:<Object>` of an `sObject`, and how a double (always with a fraction digit) and a date with a time (UTC with milliseconds and `Z`) are written.

## What the code does today

| Area | Where | Today |
|---|---|---|
| Parse | `workflow/parse.go:13` `otherTypes`, `model.go` `Other` | kind and name only; the raw element is kept in `workflow_actions.source` |
| Store | `workflow/store.go` `Merge`, `Remove` | `sc_setup.workflow_actions` has no id column; `Remove` refuses while a rule uses the action |
| Check | `metadeploy/workflow_check.go:112` | `outbound-not-sent`, not runnable: a rule with nothing else is stored inactive |
| Dry run | `dryrun/workflow.go` | `workflow-action-not-run` for any missing action |
| Run | `records/workflow_task.go:89` `workflowTasks`, called from `finishWorkflow`, `workflow_run.go` `runWorkflowItem` and `approval_steps.go` | every type but `Task` is skipped |
| Flow | `flow/compile_calls.go` `call`, `flow/run/action.go` | only `emailSimple` and External Service actions |
| Outbox | `mail/outbox/worker.go` (494 lines), `sc_flow.email_outbox` | the model for claim, lease, tenant rotation and clock; not shared, because its sends, kinds and retries differ |
| Callout | `callout.Client.Exchange` | takes any request with a tenant and a label; needs no credential |
| Rehearsal | `public.tenants.rehearsal` | mail and flows of a rehearsal tenant are never sent |
| Org id | `platform/oauth_secrets.go:83` `orgID` | unexported |

## Decisions made while planning

The record holds each as a D98 row.

- **D98-01 Address rule.** Deliveries go through the process's `callout.Client`: public addresses over https by default; `SALESCOMPEL_CALLOUT_ALLOW` opens others, and plain `http`. This is the answer to the brief's "Decisions needed" and the rule Plan 104 already set (D104-15, D104-47). An `http://` endpoint deploys, with a warning that it is only reached when allowlisted.
- **D98-02 Data at delivery.** The queue holds the record's id, never its values. The worker reads the record when it sends (S1), as the "User to send as" (S4), with that user's object, field and record access. A record that is deleted, or that the user can't see, gives a notification whose `sObject` holds the record's `Id` and nothing else *(the deleted case documented in S7, its form and the hidden case assumed)*. A field the user can't read is left out.
- **D98-03 No session id.** `SessionId` is always sent empty (`xsi:nil`), whatever `includeSessionId` says (S11). A deploy with `true` succeeds and warns.
- **D98-04 A switch per message.** `sc_flow.outbound_messages.sending`. It starts on in one case only: a deploy that isn't held creates a message that wasn't in `workflow_actions` before the merge. **Off** in every other case: messages stored before this plan, a file from before Plan 73 that is merged at the next deploy, a message that replaces such a file when it can't be read, a stored message that has no `outbound_messages` row yet, and those that `import load` creates. Otherwise an upgrade, or a test in an imported org, would start calling real endpoints that nobody expected. An import only queues a deploy job, which a server's worker may run, so the hold is stored with the job, in its own column (D98-05), and read by whichever engine runs it. It is no `DeployOptions` field (the job's `options`): REST and SOAP can't set it. A job queued before the upgrade is held, because it doesn't say where it came from. While it is off nothing is queued. An admin turns it on in Setup; a redeploy doesn't change it, with one exception: a held job that gives a message another `endpointUrl`, other `fields` (their order, their case and `Id` don't count) or another `integrationUser` turns its switch off and warns (`outbound-held`), because nobody has agreed yet to where the message goes now, what it sends and as whom. Another `apiVersion` doesn't count, because it only goes into the two URLs of D98-16. A held job that changes a rule, a field or the user's permissions leaves the switch alone. A stored message that can't be read counts as one with another endpoint, because it may have been any. Turning it off keeps the queued deliveries but doesn't send them; they expire like others. A server from before this plan deletes a message without its row; the next deploy or start of the metadata worker removes the row. If such a server also stores the message again before that, the message keeps the old id and switch: older and newer servers shouldn't run beside each other for longer than an upgrade takes. *(assumed: our design; Salesforce has no such switch.)*
- **D98-05 Tables** (the two new ones in `sc_flow`, so the records login may write them; RLS forced):
  - `sc_setup.metadata_jobs` gets `hold_outbound boolean NOT NULL DEFAULT true`. Jobs from REST, SOAP and Setup write false, `import load` writes true, and a job that an older server queues gets the default.
  - `outbound_messages`: `(tenant_id, id)` with id prefix `04k`; `sobject_type`, `name` (unique per tenant and object in any case); `sending boolean NOT NULL`; `runs boolean`, the result of the last check, for the catalog (Task 8), empty while nothing has checked the message; `created_at`. The id is the `ActionId` and survives a redeploy. The definition itself stays in `workflow_actions`. The migration writes the ids with a helper as `0037_workflow_rules.sql` does (`sc_setup.id_checksum`) and leaves `runs` empty, because the check is Go code. The metadata worker fills it for every tenant when it starts, and `import load` for its own tenant, as both convert External Services today. So a flow can use an upgraded message without a redeploy.
  - `outbound_deliveries`: `(tenant_id, id)` with id prefix `04l`, which is the notification's `Id` and stays the same on every retry, so a receiver can spot a repeat (S1; S2 can also be read as the record's id, which `sObject` always carries: *assumed*); `message_id` (FK, `ON DELETE CASCADE`), `record_id`, `state` (`pending`, `sending`, `failed`), `attempts`, `due_at`, `expires_at`, `lease_owner`, `lease_until`, `last_error`, `last_status`, `created_at`, `updated_at`. A CHECK ties a lease to `sending`. Indexes for the claim, the lists and the cascade. A delivered row is deleted.
- **D98-06 Batches.** The claim first locks one `outbound_messages` row (`FOR NO KEY UPDATE SKIP LOCKED`): the one with the oldest due delivery among those with `sending` on and no live lease. A plain `FOR UPDATE` would also skip a message while any save that queued it is still open, because the foreign key holds `FOR KEY SHARE` until that save ends, and it would block such saves. A second statement, after the lock, checks again that the message has no live lease, because the first one can have a snapshot from before another claim's commit. Then it takes that message's oldest due delivery and up to 99 more due ones with the same number of attempts. One envelope, one `Ack`, one outcome for all of them (S2). The envelope stops growing at 4 MiB, but always holds one notification, even a larger one; the rest goes back to the queue without an attempt. Two deliveries of one record in a batch are two notifications.
- **D98-07 One call per message at a time.** The locked message row makes this hold for two claims at the same moment; locks on deliveries alone would not. One slow endpoint holds one worker, and a message that is off is never claimed, so it can't hold up the others. Tenants rotate as in the email outbox.
- **D98-08 Acknowledged** means: status 200 and a SOAP 1.1 envelope whose body holds `notificationsResponse` with `Ack` `true` or `1`, in the namespace of S2. Everything else is a failed attempt: another status, a redirect, a fault, `false`, no or malformed XML, a timeout after 60 seconds, an address refusal. The answer is read up to 1 MiB by a small `encoding/xml` token reader in `internal/outbound` that refuses directives and bounds depth and elements (`mdapi.ParseTree` drops namespaces, so it can't check them). Besides UTF-8 it reads a declared `us-ascii` or `ISO-8859-1`; an answer in any other encoding is a failed attempt *(assumed)*. *(assumed, but for the timeout and the `Ack` element.)*
- **D98-09 Retry.** After a failed attempt the wait is 1, 2, 4, 8, 16, 32 and 64 minutes, then 2 hours each time (the cap is documented, the start is assumed). At `expires_at`, 24 hours after queueing, the delivery becomes `failed` without another attempt: the claim takes only deliveries that haven't expired, and every round expires the others, also those of a message that is off. An unknown outcome (an expired lease) counts as an attempt and is sent again: at least once (S1). `callout.KindLimit` puts the batch back for 5 seconds later without counting an attempt.
- **D98-10 Failed deliveries** stay listed for 7 days for every message, then are deleted; `useDeadLetterQueue` is stored without effect. Differs from S8, where only messages set to keep failures list them. Retry on a failed one: `pending`, due now, a new 24 hours; on a waiting one: due now. Neither resets `attempts`. A delivery being sent can be neither retried nor deleted (409).
- **D98-11 Errors.** `last_error` is one of a closed set (`address`, `timeout`, `transport`, `size`, `status`, `ack`, `user`, `message`, `interrupted`), with the HTTP status beside it. Never a response body, a URL or a field value, there or in a log line.
- **D98-12 "User to send as"** is found by username, in any case, when the message is sent. A missing or inactive user is a failed attempt (`user`), so an admin can correct it within the 24 hours. A deploy can't check it: the snapshot holds no users, as with a task's assignee.
- **D98-13 Deploy checks.** `endpointUrl` must be an absolute `http` or `https` URL without a user name, a fragment or a port outside S3's; `apiVersion`, `integrationUser` and `name` must be there; every field must exist on the object, once. A message in a deployed file that fails one of these, or that can't be read, is a component failure (`outbound-incomplete`), used by a rule or not. This also refuses a file that deployed before this plan: a tenant that deploys its own incomplete file again after the upgrade has to complete it first. `apiVersion` is a whole number with or without `.0` *(assumed; S6 has a double)*. S6's lower bounds (8.0, then 18.0 or later) aren't checked, because the version only goes into the URLs of D98-16 *(assumed)*. S6 also requires `includeSessionId` and `protected`; a file without them deploys and counts as false *(assumed)*, because neither has an effect here. Address, location, Base64 and encrypted fields can't be sent, and neither can any field whose definition is only stored, such as a formula that isn't calculated here, because it has no value: `outbound-field-unsupported`. That is no component failure, but the action doesn't run, and the deploy warns about it, whether a rule uses the message or not. `Id` may be listed and is always sent. A message stored before this plan can fail the checks as well, but no deploy carries it, so there is nothing to refuse. A rule that uses it reports `outbound-incomplete` among its missing actions; the server no longer reports the code `outbound-not-sent` of Plan 73. It is never a reason that stops the rule: `recheckWorkflow` would then refuse every later deploy of a tenant whose active rule uses such a message. An active rule whose only action was such a message has nothing left to run; it refuses no later deploy either, as long as it had nothing to run before that deploy. Apart from the component failures above, a message refuses a deploy in two cases: the deploy turns its `runs` from true to false while an active rule or a flow of D98-15 uses it, or a message in the deploy's own file is incomplete once the deploy is done, because the same deploy deletes a field that it sends. Both show at the end of the deploy, so a check-only deploy doesn't report them. D98-15 refuses some deletes besides.
- **D98-14 Flow.** `actionType` `outboundMessage`, `actionName` `<Object>.<Name>` or `<Name>` *(assumed)*, only in an after-save record-triggered flow and only for a message of the triggering object (S10); on its scheduled and asynchronous paths too *(assumed)*. S10 has no input; an `SObjectRowId` input is accepted when it is `$Record.Id` *(assumed)*, and any other input is refused. A message that doesn't exist, or can't run (D98-13), stops the activation. A message whose switch is off does nothing, without a fault. Process Builder keeps refusing the action.
- **D98-15 Deleting a message.** Its `outbound_messages` row and its deliveries go with it on every way a message goes, as they have no definition to be built from. A message created later under the same name starts anew.
  - The action alone (`workflow.Remove`) is refused while a rule, an approval process or a flow version that is active or has waiting actions uses it.
  - The whole `Workflow` file (`workflow_destructive.go`) is refused while an approval process or such a flow version uses one of its messages. Its rules go with it; an active one refuses the delete, as today. For both, the deploy result says how many deliveries went.
  - **Exception:** a deleted object (`metadata.deleteWorkflowTx`) and a `Workflow` file deployed for an object that doesn't exist (`metadeploy/workflow_rules.go`) aren't refused for a flow and report no number. Both go through `metadata.ClearWorkflowTx`. Deleting an object isn't refused for its flows today, and a flow can only use a message of its own triggering object (D98-14), so no record is left that could start it, unless the object is created again (G98-08). A path that is still waiting fails as it does today, because its flow no longer compiles without the object (`flow/schedule/paths.go`): the item keeps the error and is tried again like any other failed item.
- **D98-16 `EnterpriseUrl` and `PartnerUrl`** are the server's public URL with `/services/Soap/c/<apiVersion>/<org id>` and `/services/Soap/u/<apiVersion>/<org id>`. The form of both is *(assumed)*. The enterprise endpoint doesn't exist yet (Plan 90).
- **D98-17 Limits.** Queueing counts against no governor limit, as workflow tasks don't (D73-05).
- **D98-18 What a save queues.** A rule queues one delivery per message, also when its immediate actions or the actions of one time trigger list the message twice. Two rules that use one message give two, and so do a rule's immediate actions and its time trigger. Whether a message can be sent is checked in the save, on the save's own catalog and with the check of the deploy (D98-13), not read from `runs`, which an older server may have left behind. A record that is deleted after its rule fired, such as by the automation of the rule's task, still sends its message, as one that is deleted before the delivery does (D98-02). One that is deleted earlier in the save fires no rule. *(assumed)*

## Decisions needed

- **The switch of D98-04.** The brief doesn't name it. It is planned because the alternative is an upgrade or an import that starts calling outside systems by itself; the maintainer may prefer another way to hold messages back.
- **Approval processes.** The brief names the workflow and the flow action. S9 also lists approval processes, whose outbound messages are skipped today (D75-05). This plan leaves them out (G98-01). Adding them is one call beside `workflowTasks` in `approval_steps.go`; the maintainer may ask for it in review.

## Gaps (details in the record)

| ID | Gap |
|---|---|
| G98-01 | Approval processes and entitlement processes don't send outbound messages. |
| G98-02 | The profile permission Send Outbound Messages doesn't exist here, so an integration's own updates can trigger a new message (S3 warns about the loop; the permission is on S4). The switch of D98-04 stops one. |
| G98-03 | No client certificate (two-way TLS); certificates are checked against the system roots (G104-04). |
| G98-04 | `useDeadLetterQueue` has no effect; failures are always listed for 7 days. |
| G98-05 | No editor in Setup: messages come from a deploy. |
| G98-06 | The WSDL names no enterprise WSDL that exists here (Plan 90), and an `sObject` in it holds only the message's own fields. |
| G98-07 | Nothing observed: no authorized org. The assumed list above is what an observation should check. |
| G98-08 | A deleted object that is created again without its message, while a flow that sends it stayed active: every save that would start the flow fails. |

## Global Constraints

- Clean room (`CLEAN_ROOM.md`): public documentation only, in our own words. The WSDL is generated by our code from S2's structure, not copied from a sample.
- **No row, no message.** A delivery exists only if its save committed. No transaction is open during the HTTP call.
- Record values are read only at delivery, only as the "User to send as", through the records service (`records.Tx`), never by direct SQL.
- Nothing is sent for a rehearsal tenant (`public.tenants.rehearsal`) or for a load (`p.Load` already skips the workflow stage; flows too).
- No source file over 500 lines. New code goes into new files; `mail/outbox/worker.go` (494) isn't touched.
- No test compares elapsed time to a limit. The worker takes its clock; the 24 hours pass on it. Endpoints in tests are local listeners, opened with the client's test allowlist.
- New endpoints go into `api/candidate-openapi.yaml` with `x-source: docs/compat/plan-98-outbound-messages.md`. UI text goes into all five locales. Web work follows `docs/ui-ux.md`.
- The migration takes its number at merge.
- **Checks before every commit:** `gofmt -l .` prints nothing, `go vet ./...`, the task's tests with `-count=1` on a throwaway PostgreSQL 17, `sh scripts/check-file-size.sh`; in `web/` `npm test` and `npm run build`; in `compat/clients/node/` `npm run typecheck`, `npm run format:check` and the task's tests. After each commit `scripts/check-dco.sh upstream/main HEAD`, from Task 3 on also `scripts/check-migrations.sh upstream/main HEAD`. Before the push `npm --prefix compat/clients/node run check`. Acceptance and Playwright run in Actions.
- Tasks 3, 4 and 7 to 11 get an independent review of the final diff before the commit: they touch the migration, metadata deploy, the save pipeline, permissions or the way out to the network.

## Security analysis and Review Focus

1. **SSRF through `endpointUrl`.** The address rule is `callout`'s and is tested there. Here `TestDeliveryUsesAddressRule`: a loopback endpoint fails with `address` and the listener sees no connection; a redirect to loopback is not followed.
2. **Data the sender may not see.** `TestDeliveryAsIntegrationUser`: a field without read access is absent, a record without sharing gives no data, an inactive user sends nothing. The user who triggered the save has more access in each case.
3. **Data of another organization.** `TestOutboundIsolation` (both tables, records login), `TestClaimStaysInTenant`.
4. **Messages after an upgrade or an import.** `TestOutboundUpgrade` (existing messages have `sending` off), `TestHeldMessageQueuesNothing` (an active rule), `TestImportHoldsMessages` (the job run by another engine), `TestQueuedJobIsHeld` (a job from before the upgrade), `TestRecreatedMessageStartsAnew` (each way of D98-15).
5. **XML injection and invalid characters.** `TestEnvelopeEscapes`: markup, `]]>`, control characters that XML 1.0 forbids, a lone surrogate. They are escaped or replaced, and the envelope parses.
6. **A hostile answer.** `TestAckReader`: entity declarations, deep nesting, 1 MiB and a byte, an `Ack` outside the body, two `Ack`s, another namespace. None counts as acknowledged.
7. **A leak through errors.** `TestDeliveryErrorsHideAnswer`: a marker in the answer, in each part of the URL (host, path, query) and in a field value is found neither in the row, the Setup answers nor captured logs.
8. **Setup without rights.** Every endpoint and the WSDL answer 403 without Modify All Data and 404 for another tenant's id.
9. **Two workers.** `TestClaimOnce` (one delivery, two workers), `TestOneCallPerMessage` (two claim transactions open at once, and one that starts before the other commits), `TestOpenSaveHidesNoMessage` (a save that queued the message is still open; neither waits for the other), `TestOffMessageBlocksNone`, `TestLeaseLost` (a worker whose lease expired sends nothing and changes nothing).

---

### Task 1: Record and change

**Files:** `docs/compat/plan-98-outbound-messages.md`, `docs/compat/README.md`, `openspec/changes/plan-98-outbound-messages/{proposal.md,tasks.md,specs/outbound-messages/spec.md}`

- [ ] Write the sources, the D98 and G98 rows with their marks, and what an observation should check.
- [ ] `npm --prefix compat/clients/node run check` accepts the change. Commit.

### Task 2: Read the message's fields

**Files:** `internal/workflow/{model.go,parse.go,load.go,source.go,store.go}`, `internal/metadeploy/{workflow_rules.go,workflow_preview.go}`, new `internal/workflow/outbound.go` and `outbound_test.go`

- [ ] `OutboundMessage{Name, Label, Description, Endpoint, User, APIVersion, Fields, IncludeSession, DeadLetter, Protected}`; `Set.Messages map[string]OutboundMessage` beside the unchanged `Others` entry.
- [ ] `Load` reads `source` for this kind and parses it, so rows stored before this plan work. A stored element that can't be parsed gives a message marked invalid, never an error for the whole object.
- [ ] `Merged` carries `Messages` as it does `Others` (a file's message replaces the stored one of the same name in any case), because the deploy check runs on the merged set. The copies of a set's maps (`Cached`, `deployed` in `workflow_rules.go`) and `workflowPreview.remove` include them.
- [ ] `CheckOutbound(snapshot, object, message) (runs bool, problems)` with the rules of D98-13 lives here, because `internal/records`, `internal/metadeploy` and Task 8 need it and `metadeploy` imports `records`.
- [ ] Tests without a database: every field, repeated and missing elements, namespaces, a file parsed and a row loaded give the same message. `Merged` keeps a stored message that the file omits and replaces one in another case. `Cached` returns a copy the caller owns.

### Task 3: Tables

**Files:** new `internal/migration/migrations/00NN_outbound_messages.sql`, `internal/migration/migrate.go`, new `internal/migration/outbound_messages_test.go`

- [ ] Both tables of D98-05 with owner, forced RLS, the `tenant_isolation` policy and grants, as in `0036_flow_calls.sql`.
- [ ] Insert one `outbound_messages` row for each stored `workflow_actions` row of kind `OutboundMessage`: a new `04k` id, `sending` false, `runs` empty (D98-05).
- [ ] `metadata_jobs.hold_outbound`, default true, so a job that is pending at the upgrade is held.
- [ ] `TestOutboundIsolation`, `TestOutboundUpgrade` (`sending` off, `runs` empty, valid ids, a pending job held; that nothing is queued is Task 7's test; a `source` as `0037_workflow_rules.sql` writes it loads with every field), the CHECKs, the cascade, and the privilege audit (`runtime_privileges.go` covers `sc_flow`; the identity login gets nothing).

### Task 4: Deploy, delete and dry run

**Files:** `internal/workflow/store.go`, `internal/metadeploy/{workflow_check.go,workflow_rules.go,workflow_destructive.go,workflow_preview.go}`, new `internal/metadeploy/workflow_outbound.go` and test, `internal/metadeploy/{jobs.go,worker.go}`, `internal/metadata/workflow_tx.go`, `internal/dryrun/workflow.go`, `internal/platform/{load.go,metadata_worker.go}`

- [ ] `Merge` keeps the `outbound_messages` row (insert, rename in another case, keep `id` and `sending`, but turn `sending` off when a held job brings another endpoint, other fields or another user to send as). A new row has `sending` on only when the message wasn't in `workflow_actions` before the merge, the job isn't held and the file isn't one from before Plan 73 (D98-04). A row that is already there is replaced, with its deliveries, whenever the message wasn't in `workflow_actions` before the merge, also when the job is held or the file is one from before Plan 73 (the new row is then off): an older server can delete a message and leave its row, and the new message must not inherit the id or the switch. This needs a deploy or a start of the metadata worker between that delete and the next time the message is stored; without one it inherits both (D98-04).
- [ ] `StartDeploy` writes `hold_outbound` false; `import load` queues its job with true; `claim` reads it.
- [ ] `runs` is written by the `Workflow` step after the merge, and again for all of the tenant's messages at the end of every deploy, also one without an active rule. Rows where it is empty are filled when the metadata worker starts and before `import load` deploys (D98-05).
- [ ] The checks of D98-13 (`workflow.CheckOutbound`) run for every message in the file, used or not: `outbound-incomplete` there is a component failure, which names the message and never the URL. For a rule, a runnable message counts as a runnable action. One that can't run is a missing action, never a reason (D98-13): `outbound-field-unsupported`, or `outbound-incomplete` for a stored message that the file doesn't bring; `outbound-not-sent` goes away. Warnings, for every message in the file, used or not: `outbound-field-unsupported`, `outbound-plain-http`, `outbound-session-ignored`, `outbound-held`.
- [ ] `recheckWorkflow` refuses a deploy that turns `runs` from true to false under an active rule, such as one that deletes a field the message sends. A message that couldn't run before the deploy refuses nothing, unless the deploy's own file brings it and it is incomplete at the end (D98-13).
- [ ] Delete: D98-15 for rules and approval processes, the rows that go with a message on every way, and the number of deliveries. (Flows follow in Task 8.)
- [ ] Dry run: a runnable message is reported as supported, with the held warning.
- [ ] `workflow_rules_test.go:130` pins `outbound-not-sent` for a message that has only a name. It calls `CheckWorkflowRule` without a deploy, so the message counts as a stored one. That input now fails the checks of D98-13, so its expected code becomes `outbound-incomplete`; it stays the one missing action of a rule that runs. A new case with a complete message is runnable and has none missing.
- [ ] Tests: `TestImportHoldsMessages`, `TestQueuedJobIsHeld`, `TestRecreatedMessageStartsAnew` (also with a row whose message an older server deleted: by a deploy that is not held, by a held job and by a file from before Plan 73); a file with an incomplete or an unreadable message is refused, without a rule and also when the same message is already stored; one with an unsupported field deploys with the warning, also when no rule uses it; a stored message without a row stays off after a redeploy; an active rule with an incomplete stored message doesn't stop an unrelated deploy; a deleted field refuses one; an upgraded message gets its `runs` at the worker's start.

### Task 5: Envelope, acknowledgment and retry schedule

**Files:** new `internal/outbound/{envelope.go,ack.go,retry.go}` with tests, no database

- [ ] `Envelope(Header, []Notification) ([]byte, int, error)`: the elements of S2 in order; `sObject` with `xsi:type="sf:<Object>"`, `sf:Id` first, then the fields in the object's order; values by field type (`xsd:double` without an exponent, `xsd:date`, `xsd:dateTime` in UTC with milliseconds, booleans, ids with 18 characters, checked); empty fields left out. The int is how many notifications fitted into 4 MiB, at least 1, even when the first alone is larger.
- [ ] Headers: `Content-Type: text/xml; charset=utf-8`, `SOAPAction: ""`.
- [ ] `ReadAck([]byte) bool` (D98-08) and `Backoff(attempts int) time.Duration` (D98-09).
- [ ] Tests: a golden envelope written by hand from S2, review items 5 and 6, every field type, the schedule up to its cap.

### Task 6: WSDL

**Files:** new `internal/outbound/wsdl.go` with tests, no database

- [ ] One document per message: the three schemas (`ent` `ID`; `ens` `sObject` and the object with its selected fields and `SoapType`; `tns` as in S2), messages, port type, a document/literal binding over HTTP and a service whose address is the endpoint. Names `NotificationPort`, `NotificationBinding`, `NotificationService`, port `Notification` *(assumed)*.
- [ ] Tests: the document parses, every `type` and `element` reference resolves inside it, and the envelope of Task 5 for the same message holds exactly the elements the schema declares, in its order.

### Task 7: Queue from workflow rules

**Files:** new `internal/records/workflow_outbound.go` and test, `internal/records/{workflow_task.go,workflow_run.go}`

- [ ] `workflowMessages(ctx, set, refs)` after `workflowTasks` in `finishWorkflow` and `runWorkflowItem`. Not in `approval_steps.go` (G98-01).
- [ ] It inserts one delivery per rule and message, in the save's transaction and savepoint, due at the unit's time, and marks the unit written. A message that is off, invalid or can't run does nothing.
- [ ] Tests: `TestHeldMessageQueuesNothing`; create and update; a batch of 200 with one refused record queues 199; a rollback and an `allOrNone` failure queue nothing; a time-dependent action; a load queues nothing; the switch off; two rules with one message give two deliveries.

### Task 8: Flow action

**Files:** new `internal/flow/compile_outbound.go` and test, `internal/flow/{compile_calls.go,graph types}`, new `internal/flow/run/outbound.go` and test, `internal/records/workflow_outbound.go`, `internal/metadata/{model.go,catalog.go}`, `internal/metadeploy/{engine.go,workflow_rules.go,workflow_destructive.go}`, `internal/dryrun/flow.go`

- [ ] The catalog snapshot carries, per object, the names of the messages with `runs` set, read from `outbound_messages` (`metadata` can't import `workflow`). The revision bump in `workflow.Merge` and `Remove` refreshes it.
- [ ] One bundle can hold a flow and its message: `Workflow` ranks before `Flow` (`engine.go`, today 90 against 70), and validation lays the file's messages over its snapshot, as `external_services.go` `addService` does, because its transaction is read-only. Tests: one bundle with both, in a deploy and in a check-only deploy; every other rank keeps its order.
- [ ] Compile by D98-14; every refusal names the element. Before-save, before-delete, screen, autolaunched and schedule-triggered flows and processes keep the refusal.
- [ ] Run: queue through `Automation.QueueOutbound`, with `markWritten`, for the interview's triggering record. It loads the message in any case of its name, checks that the message is of the record's own object, and shares one check with the workflow rules (D98-18). The activation reads `runs` through the catalog instead: `flow` sees only the snapshot, every deploy writes `runs` again at its end, and a value that an older server left behind can at worst let a flow activate whose element then faults, or fail a save; it never sends anything. A message that the catalog no longer lists fails the save, because the active flow no longer compiles (D98-14). One that is still listed, but that the check of the save finds gone or unfit to be sent, faults the element; one that is off does nothing, and neither it nor any other call that queued nothing marks the unit written, so a callout may follow.
- [ ] Deleting a message, alone or with its `Workflow` file, and a deploy that makes it unable to run, are refused while a flow of D98-15 uses it, as `external_services_destructive.go` does for registrations. `writeMessageRuns` and the exemption for rules that had nothing to run (`messagesBefore.idle`) know only rules today. Deleting the object isn't (D98-15); a test shows that it succeeds with an active flow and that a waiting path sends nothing.
- [ ] The import checks its tenant's stored messages before it deploys (`load.go`, Task 4). Its own deploy checks them again at its end, so Task 4 has no test that sees the first check. Here one can: an import whose flow uses a message stored before this plan.
- [ ] Tests: the immediate, scheduled and asynchronous path; a fault connector; a rollback; a wrong object; the inputs; a graph with a callout segment.

### Task 9: Delivery worker

**Files:** new `internal/outbound/{queue.go,worker.go,build.go}` with tests

- [ ] `Worker{Pool, Records, Client, OrgID, PublicURL, Name, Lease, Poll, Now, TenantScope}`; `Records` runs a function as a tenant's user, as `schedule.Worker.Records` does.
- [ ] A round: expire (every round) and prune (hourly per tenant), both also for a rehearsal tenant, whose saves queue although nothing is sent; expiry takes its rows with `FOR UPDATE SKIP LOCKED`, so it can't deadlock with a deploy that deletes them; claim (D98-06, D98-07: the message row `FOR NO KEY UPDATE SKIP LOCKED`, then the check for a live lease in a second statement; lease 3 minutes), build in a second transaction as the "User to send as", check and renew the lease in a committed statement right before the send (as `authorize` does in the email outbox), send with a 60-second timeout and no open transaction, record the outcome only while the lease is still ours, and release the response.
- [ ] The switch and the definition are read again when building: off puts the batch back without an attempt; a missing or invalid definition is `message`. An `Envelope` error doesn't say which notification it came from: one value that can't be written must fail its own delivery, not the whole batch. An envelope always holds at least one notification, so one alone can be larger than the 12 MiB that `callout` sends (`MaxRequestBytes`): that delivery fails with `size`.
- [ ] A panic keeps the worker alive and the lease in place.
- [ ] Tests on a fake clock with a local listener: delivered, `Ack` false then true, 500, redirect, timeout, 24 hours to `failed`, 7 days to deleted, the limit answer, review items 1 to 3, 7 and 9, latest data and a deleted record, a batch of 3 with one invisible record, the 4 MiB cut (lowered through a seam).

### Task 10: Run the worker in `serve`

**Files:** `internal/platform/oauth_secrets.go` (export `OrgID`), new `internal/platform/outbound_worker.go`, `cmd/salescompel/serve.go` and its tests

- [ ] `--outbound-workers`, default 2, 0 disables; their own records pool; the process's one `callout.Client`; the resolved public URL. The channel that joins the workers grows to 5.
- [ ] Tests: flag parsing, the worker starts and stops with `serve`, a delivery end to end, a rehearsal tenant sends nothing.

### Task 11: Setup endpoints

**Files:** new `internal/platform/http_outbound_messages.go` and test, `http_setup_routes.go`, `api/candidate-openapi.yaml`, new `compat/clients/node/src/candidate-openapi-outbound-messages.ts`

- [ ] `GET candidate/outboundMessages` (object, name, endpoint, user, switch, whether it can run, counts of waiting and failed); `GET …/{id}` (definition, the rules and flows that use it); `PATCH …/{id}` with `sending`; `GET …/{id}/wsdl` as `text/xml`.
- [ ] `GET candidate/outboundDeliveries?state=waiting|failed&before=…` (100 a page, waiting ones oldest first, by `created_at` and id; a row whose save commits late can fall behind the cursor and shows after a reload); `POST …/{id}/retry` (a new `records.OutboundLifetime`); `DELETE …/{id}`.
- [ ] Modify All Data on each (S8). Contract test with real exchanges, as `http_flow_failures_openapi_test.go`.

### Task 12: Setup page

**Files:** new `web/src/setup/{OutboundMessages.vue,OutboundMessageDetail.vue,outbound-messages-api.ts}`, `web/src/{router.ts,api.ts,app/routes.ts,app/navigation.ts}`, `locales/messages/*.json`, `web/test/outbound-messages*.test.ts`

- [ ] The messages with their switch; the waiting and the failed deliveries with record link, attempts, next attempt and error text; Retry; Delete with a confirmation; the detail as a full-page modal with the WSDL download.
- [ ] Turning a message on names the endpoint, the fields and the user to send as, and asks for a confirmation, because it starts calls to an outside system. When deliveries wait from before it was turned off, the confirmation says how many, and that they go to the present endpoint, with the present fields and as the present user to send as, whatever these were when the deliveries were queued.
- [ ] Empty, loading and error states; the workflow rules page no longer counts these actions as not run.

### Task 13: Client and browser coverage

**Files:** `compat/clients/node/src/` (a new steps file and its group), `compat/fixtures/plan-98/`, `web/test/outbound-messages.spec.ts`

- [ ] Acceptance: deploy a rule with a message, a listener on an allowlisted address, a record change, the received envelope checked against the downloaded WSDL, `Ack` false then true, Retry, retrieve equal to the deploy, delete.
- [ ] Browser: the page, the switch, a failed delivery, the download. Both run in Actions only.

### Task 14: Documentation and final review

- [ ] `docs/compatibility.md` (workflow rules, flows, approval processes, G73-02), the Plan 73 and Plan 75 records where they say that nothing is sent, the deployment page (`--outbound-workers`, `SALESCOMPEL_CALLOUT_ALLOW`, what an upgrade holds back), `docs/packages.md`, the README of the paths, the OpenSpec tasks.
- [ ] Final review of the whole branch by a strong model; the local checks; the lab check; push.
