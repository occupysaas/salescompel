# Plan 98 — Outbound messages: sources and decisions

Status: 2026-12-31, built; the acceptance steps and the browser journey run first
in the CI of the pull request. Written before the code and corrected with it. The
[plan](../superpowers/plans/2026-12-30-plan-98-outbound-messages.md) holds the
tasks; it is a Short plan, so there is no separate spec. This record holds the
sources, the marks, the decisions D98-01 to D98-19, the gaps G98-01 to G98-09,
the tests and what an observation should check. Issue [#194](https://github.com/occupysaas/salescompel/issues/194).

Builds on [Plan 73](plan-73-workflow-rules.md) (Workflow Rules),
[Plan 69](plan-69-after-save-flows.md) (after-save flows),
[Plan 71](plan-71-subflows-actions.md) (core actions and the email outbox) and
[Plan 104](plan-104-named-credentials-callouts.md) (the callout runtime).

Policy: [CLEAN_ROOM.md](../../CLEAN_ROOM.md). The maintainer has authorized no
Salesforce org for this plan, so nothing here is `observed`. No Salesforce
implementation, CLI, plugin or library source was read.

- `documented`: read on the public page named.
- `assumed`: a SalesCompel choice, or our own reading where the pages are silent.

## Sources

All pages were opened in a browser on 2026-12-30.

| ID | Page | What it says, in our words | Mark |
|---|---|---|---|
| S1 | [Understanding Notifications](https://developer.salesforce.com/docs/platform/api/guide/sforce-api-om-outboundmessaging-notifications.html) | Up to 100 notifications per SOAP message. The latest data is sent, not the data at the time of the change. Queued and sent by a background process. Kept until sent or 24 hours old. The retry interval grows exponentially, to at most 2 hours. Order isn't kept, and a message can arrive more than once. | documented |
| S2 | [Outbound Messaging WSDL](https://developer.salesforce.com/docs/platform/api/guide/sforce-api-om-outboundmessaging-wsdl.html) | Namespace `http://soap.sforce.com/2005/09/outbound`, qualified. `notifications`: `OrganizationId`, `ActionId`, `SessionId` (nillable), `EnterpriseUrl`, `PartnerUrl`, `Notification` (at most 100). A notification: `Id`, `sObject` of the object's type in `urn:sobject.enterprise.soap.sforce.com`. `notificationsResponse`: `Ack` (boolean); one `Ack` answers every notification of the message. | documented |
| S3 | [Building a Listener](https://developer.salesforce.com/docs/platform/api/guide/sforce-api-om-outboundmessaging-listener.html) | Ports 80 (http), 443 (https) and 1024 and up. The certificate must be valid and match the host. The user whose updates come from the listener shouldn't have the permission Send Outbound Messages, or messages can loop. | documented |
| S4 | [Setting Up Outbound Messaging](https://developer.salesforce.com/docs/platform/api/guide/sforce-api-om-outboundmessaging-setting-up.html) | The "User to send as" controls which data is visible. The API version is the one at creation. The profile permission Send Outbound Messages, when off, stops a user's changes from sending any. The status page shows attempts; Retry sets the next attempt to now; Del removes the message from the queue. | documented |
| S5 | [Considerations for Security](https://developer.salesforce.com/docs/platform/api/guide/sforce-api-om-outboundmessaging-security.html) | The receiver checks the organization id. Certificates are checked. | documented |
| S6 | [Metadata API, Workflow](https://developer.salesforce.com/docs/platform/api-metadata/references/meta-types/metadata-workflow.html) | `WorkflowOutboundMessage`: `apiVersion`, `endpointUrl`, `includeSessionId`, `integrationUser`, `name`, `protected` required; `description`, `fields`, `useDeadLetterQueue` optional. `apiVersion` is a double, 8.0 or 18.0 and later. The example lists `Id` among the fields and an `http://` endpoint. | documented |
| S7 | Help, [Considerations for Outbound Messages](https://help.salesforce.com/s/articleView?id=platform.workflow_om_considerations.htm&type=5) | Timeout 60 seconds. A record deleted before delivery gives a notification without data. | documented |
| S8 | Help, [Track the Delivery Status](https://help.salesforce.com/s/articleView?id=platform.workflow_tracking_outbound_message_delivery_status.htm&type=5) | Needs Modify All Data. Lists of waiting, oldest and failed messages; the failed ones only for messages set to keep them. Retry on a failed one gives it another 24 hours. | documented |
| S9 | Help, [Outbound Message Actions](https://help.salesforce.com/s/articleView?id=platform.workflow_managing_outbound_messages.htm&type=5) | Used by flows, workflow rules, approval and entitlement processes. Names are unique per object. | documented |
| S10 | Release notes, Winter '22, [record-triggered flows](https://help.salesforce.com/s/articleView?id=release-notes.rn_automate_flow_builder_outbound_message.htm&type=5&release=234) | An action of record-triggered flows that run after the save. The message is of the triggering object. No input: the record's id is passed implicitly. | documented |
| S11 | Release notes, Spring '26, [session IDs](https://help.salesforce.com/s/articleView?id=release-notes.rn_api_session_id_outbound_messages.htm&release=260&type=5) | Since the week of 2026-02-23 no session id is sent and `IncludeSessionId` counts as false. | documented |

The Flow page of the Metadata API doesn't mention outbound messages at all, so
the names in D98-14 have no source.

## Decisions

### D98-01 Address rule

Deliveries go through the process's `callout.Client`: public addresses over https by default; `SALESCOMPEL_CALLOUT_ALLOW` opens others, and plain `http`. This is the answer to the brief's "Decisions needed" and the rule Plan 104 already set (D104-15, D104-47). An `http://` endpoint deploys, with a warning that it is only reached when allowlisted.

Mark: assumed. Our choice; the same rule as D104-15 and D104-47.

### D98-02 Data at delivery

The queue holds the record's id, never its values. The worker reads the record when it sends (S1), as the "User to send as" (S4), with that user's object, field and record access. A record that is deleted, or that the user can't see, gives a notification whose `sObject` holds the record's `Id` and nothing else *(the deleted case documented in S7, its form and the hidden case assumed)*. A field the user can't read is left out. The endpoint, the fields and the user are those of the message at that moment, also for a delivery that was queued before a redeploy. When the catalog changes between the reading of the definition and the last check before the send, the batch goes back to the queue without an attempt, so the values are those of the fields that the definition names. A deploy or a switch that commits between that check and the request comes too late for this one request: it still goes to the old endpoint, with the old fields. That is a moment, or up to a minute while all of the process's callout slots are taken (D105-12). A change of the user comes too late as well: another username once the worker has looked the user up, a deactivation once it has read the records.

Mark: documented that the latest data is sent as the "User to send as" (S1, S4) and that a deleted record sends no data (S7); the form of that notification, the hidden record, the left-out field and which definition counts are assumed.

### D98-03 No session id

`SessionId` is always sent empty (`xsi:nil`), whatever `includeSessionId` says (S11). A deploy with `true` succeeds and warns.

Mark: documented that none is sent (S11); `xsi:nil` is assumed.

### D98-04 A switch per message

`sc_flow.outbound_messages.sending` holds the switch. It starts on in one case only: a deploy that isn't held creates a message that wasn't in `workflow_actions` before the merge. **Off** in every other case: messages stored before this plan, a file from before Plan 73 that is merged at the next deploy, a message that replaces such a file when it can't be read, a stored message that has no `outbound_messages` row yet, and those that `import load` creates. Otherwise an upgrade, or a test in an imported org, would start calling real endpoints that nobody expected. An import only queues a deploy job, which a server's worker may run, so the hold is stored with the job, in its own column (D98-05), and read by whichever engine runs it. It is no `DeployOptions` field (the job's `options`): REST and SOAP can't set it. A job queued before the upgrade is held, because it doesn't say where it came from. While it is off nothing is queued. An admin turns it on in Setup; a redeploy doesn't change it, with one exception: a held job that gives a message another `endpointUrl`, other `fields` (their order, their case and `Id` don't count) or another `integrationUser` turns its switch off and warns (`outbound-held`), because nobody has agreed yet to where the message goes now, what it sends and as whom. Another `apiVersion` doesn't count, because it only goes into the two URLs of D98-16. A held job that changes a rule, a field or the user's permissions leaves the switch alone. A stored message that can't be read counts as one with another endpoint, because it may have been any. Turning it off keeps the queued deliveries but doesn't send them; they expire like others. A server from before this plan deletes a message without its row; the next deploy or start of the metadata worker removes the row. If such a server also stores the message again before that, the message keeps the old id and switch: older and newer servers shouldn't run beside each other for longer than an upgrade takes. A message that such a server stores has a definition but no row: until the next deploy of a `Workflow` file of its object, Setup doesn't list it and rules queue nothing for it. That deploy gives it a row that is off, also when the file doesn't name the message; it warns (`outbound-held`) only about messages that its file names.

Mark: assumed. Our design; Salesforce has no such switch.

### D98-05 Tables

The two new tables are in `sc_flow`, so the records login may write them; RLS is forced.

- `sc_setup.metadata_jobs` gets `hold_outbound boolean NOT NULL DEFAULT true`. Jobs from REST, SOAP and Setup write false, `import load` writes true, and a job that an older server queues gets the default.
- `outbound_messages`: `(tenant_id, id)` with id prefix `04k`; `sobject_type`, `name` (unique per tenant and object in any case); `sending boolean NOT NULL`; `runs boolean`, the result of the last check, for the catalog, empty while nothing has checked the message; `rest_until` (D98-07); `created_at`. The id is the `ActionId` and survives a redeploy. The definition itself stays in `workflow_actions`. The migration writes the ids with a helper as `0037_workflow_rules.sql` does (`sc_setup.id_checksum`) and leaves `runs` empty, because the check is Go code. The metadata worker fills it for every tenant when it starts, and `import load` for its own tenant, as both convert External Services today. So a flow can use an upgraded message without a redeploy.
- `outbound_deliveries`: `(tenant_id, id)` with id prefix `04l`, which is the notification's `Id` and stays the same on every retry, so a receiver can spot a repeat (S1; S2 can also be read as the record's id, which `sObject` always carries: *assumed*); `message_id` (FK, `ON DELETE CASCADE`), `record_id`, `state` (`pending`, `sending`, `failed`), `attempts`, `due_at`, `expires_at`, `lease_owner`, `lease_until`, `last_error`, `last_status`, `created_at`, `updated_at`. A CHECK ties a lease to `sending`. Indexes for the claim, the lists, the cascade, the leases that ran out and the deliveries past their lifetime. A delivered row is deleted.

Mark: assumed. Storage is ours, and so are the id prefixes.

### D98-06 Batches

The claim first locks one `outbound_messages` row (`FOR NO KEY UPDATE SKIP LOCKED`): the one with the oldest due delivery among those with `sending` on and no live lease. A plain `FOR UPDATE` would also skip a message while any save that queued it is still open, because the foreign key holds `FOR KEY SHARE` until that save ends, and it would block such saves. A second statement, after the lock, checks again that the message has no live lease, because the first one can have a snapshot from before another claim's commit. Then it takes that message's oldest due delivery and up to 99 more due ones with the same number of attempts. One envelope, one `Ack`, one outcome for all of them (S2). The envelope stops growing at 4 MiB, but always holds one notification, even a larger one; the rest goes back to the queue without an attempt. Two deliveries of one record in a batch are two notifications. Right before the call a committed statement renews the lease and checks once more that every delivery is still there, that the message is on, that the catalog is still the one the envelope was built by and that the organization is no rehearsal; if not, the batch goes back to the queue without an attempt.

Mark: documented: up to 100 notifications and one `Ack` for all (S1, S2). The grouping and the 4 MiB are assumed.

### D98-07 One call per message at a time

A message has at most one request under way. The locked message row (D98-06) makes this hold for two claims at the same moment; locks on deliveries alone would not. One slow endpoint holds one worker, and a message that is off is never claimed, so it can't hold up the others. After a call that got no answer (`timeout`, `transport`, `address`) the message rests for a minute (`outbound_messages.rest_until`), also for its other deliveries and for a Retry, and then comes after what other messages had due before the rest ended. So a backlog for an endpoint that hangs can't keep all workers. Tenants rotate as in the email outbox.

Mark: assumed.

### D98-08 Acknowledged

A delivery is acknowledged when the answer is status 200 and a SOAP 1.1 envelope whose body holds `notificationsResponse` with `Ack` `true` or `1`, in the namespace of S2. Everything else is a failed attempt: another status, a redirect, a fault, `false`, no or malformed XML, a timeout after 60 seconds, an address refusal. The answer is read up to 1 MiB by a small `encoding/xml` token reader in `internal/outbound` that refuses directives and bounds depth and elements (`mdapi.ParseTree` drops namespaces, so it can't check them). Besides UTF-8 it reads a declared `us-ascii` or `ISO-8859-1`; an answer in any other encoding is a failed attempt *(assumed)*.

Mark: the timeout (S7) and the `Ack` element (S2) are documented, the rest assumed.

### D98-09 Retry

After a failed attempt the wait is 1, 2, 4, 8, 16, 32 and 64 minutes, then 2 hours each time (the cap is documented, the start is assumed). At `expires_at`, 24 hours after queueing, the delivery becomes `failed` without another attempt: the claim takes only deliveries that haven't expired, and every round expires the others, also those of a message that is off. An unknown outcome (a lease that ran out after 3 minutes, or a shutdown from the renewed lease on) counts as an attempt and is sent again after the same wait: at least once (S1). The worker renews the lease just before the call, and the call begins with its wait for a free callout slot, up to a minute, so a shutdown before the request leaves or during that wait counts as well, although nothing was sent. An error of the server itself before the renewed lease, such as of the database, and a shutdown before it are no attempt, because nothing was sent: the batch goes back for a minute, and a lasting error is met again each time, until the delivery expires. When even that can't be recorded, or the process is killed or the worker panics before the call, the lease runs out, which counts as an attempt. `callout.KindLimit` puts the batch back for 5 seconds later without counting an attempt.

Mark: documented: a growing interval, at most 2 hours, 24 hours in the queue, at least once (S1). The first interval, the steps and what is no attempt are assumed, also that a shutdown from the renewed lease on counts when nothing was sent.

### D98-10 Failed deliveries

Failed deliveries stay listed for 7 days for every message, then are deleted; `useDeadLetterQueue` is stored without effect. Differs from S8, where only messages set to keep failures list them. Retry on a failed one: `pending`, due now, a new 24 hours; on a waiting one: due now. Neither resets `attempts`. A delivery being sent can be neither retried nor deleted (409).

Mark: documented that Retry gives a failed one another 24 hours (S8). The 7 days and listing every message are assumed.

### D98-11 Errors

`last_error` is one of a closed set (`address`, `timeout`, `transport`, `size`, `status`, `ack`, `user`, `message`, `interrupted`), with the HTTP status beside it. `size` is an answer over 1 MiB or a message over the 12 MiB that a callout may send, and `message` a definition that is gone or can't be sent, or a value that can't be written, which fails its own delivery and not the batch. Never a response body, a URL or a field value, there or in a log line; a worker logs an error of the database or of the records service by its code only. Such an error before the renewed lease isn't stored (D98-09), so a delivery that expires without any attempt, like one whose message is off, is `failed` without a `last_error`.

Mark: assumed.

### D98-12 "User to send as"

The user is found by username, in any case, when the message is sent. A missing or inactive user is a failed attempt (`user`), so an admin can correct it within the 24 hours. A user who is deactivated between that lookup and the reading of the records is an error before the renewed lease (D98-09): nothing is sent, no attempt counts, and the batch goes back for a minute. A deploy can't check it: the snapshot holds no users, as with a task's assignee.

Mark: documented that this user controls which data is visible (S4). The lookup and a missing or inactive user are assumed.

### D98-13 Deploy checks

`endpointUrl` must be an absolute `http` or `https` URL without a user name, a fragment or a port outside S3's; `apiVersion`, `integrationUser` and `name` must be there; every custom field must exist on the object, and no field may be listed twice. A message in a deployed file that fails one of these, or that can't be read, is a component failure (`outbound-incomplete`), used by a rule or not. This also refuses a file that deployed before this plan: a tenant that deploys its own incomplete file again after the upgrade has to complete it first. `apiVersion` is a whole number with or without `.0` *(assumed; S6 has a double)*. S6's lower bounds (8.0, then 18.0 or later) aren't checked, because the version only goes into the URLs of D98-16 *(assumed)*. S6 also requires `includeSessionId` and `protected`; a file without them deploys and counts as false *(assumed)*, because neither has an effect here. Address, location, Base64 and encrypted fields can't be sent, and neither can any field whose definition is only stored, such as a formula that isn't calculated here, because it has no value. The same holds for a standard field that the object doesn't have here, such as `LastActivityDate`, because Salesforce may have it and the rest of the file must still deploy: `outbound-field-unsupported`. That is no component failure, but the action doesn't run, and the deploy warns about it, whether a rule uses the message or not. `Id` may be listed and is always sent. A message stored before this plan can fail the checks as well, but no deploy carries it, so there is nothing to refuse. A rule that uses it reports `outbound-incomplete` among its missing actions; the server no longer reports the code `outbound-not-sent` of Plan 73. It is never a reason that stops the rule: `recheckWorkflow` would then refuse every later deploy of a tenant whose active rule uses such a message. An active rule whose only action was such a message has nothing left to run; it refuses no later deploy either, as long as it had nothing to run before that deploy. Apart from the component failures above, a message refuses a deploy in two cases: the deploy turns its `runs` from true to false while an active rule or a flow of D98-15 uses it, or a message in the deploy's own file is incomplete once the deploy is done, because the same deploy deletes a field that it sends. Both show at the end of the deploy, so a check-only deploy doesn't report them. D98-15 refuses some deletes besides.

Mark: documented: the required elements (S6) and the ports (S3). The rest is assumed, also that a file without `includeSessionId` or `protected` deploys and that any whole API version does.

### D98-14 Flow action

The action has `actionType` `outboundMessage`, `actionName` `<Object>.<Name>` or `<Name>` *(assumed)*, only in an after-save record-triggered flow and only for a message of the triggering object (S10); on its scheduled and asynchronous paths too *(assumed)*. S10 has no input; an `SObjectRowId` input is accepted when it is `$Record.Id` *(assumed)*, and any other input is refused. A message that doesn't exist, or can't run (D98-13), stops the activation. A message whose switch is off does nothing, without a fault. Process Builder keeps refusing the action.

A flow and its message can come in one deploy: a `Workflow` file is applied before the flows. An activation goes by the stored result of the last check (`runs`), and so does every run, because it compiles the active flow against the catalog. A message without that result, without its row or without its definition therefore makes the flow one that can't run: a save that would start it fails with `CANNOT_EXECUTE_FLOW_TRIGGER`, without the element's fault connector, as with any other active flow that no longer compiles. Deploys don't lead there (D98-13, D98-15), but for a deleted object that is created again without the message while its flow stayed active; an older server can as well. When `runs` still says that the message can be sent and the check of the save (D98-18) finds that it can't, the element faults with `UNKNOWN_EXCEPTION`. The message goes out for the record that started the flow, also when the flow has copied `$Record` into a new record before. A message that is off queues nothing, so a callout may follow it in the same transaction; one that was queued counts as uncommitted work, like any write. The dry run of `import load` comes before the import checks the messages stored before this plan. It checks those that have no result yet itself, without storing one, so it reports a flow that uses such a message as the import will treat it.

Mark: documented: after the save, the triggering object, no input (S10). The names, the scheduled and asynchronous paths, the `SObjectRowId` input, the record that the message goes out for after a copy, both failure codes and the callout after a message that is off are assumed.

### D98-15 Deleting a message

Its `outbound_messages` row and its deliveries go with it on every way a message goes, as they have no definition to be built from. A message created later under the same name starts anew.

- The action alone (`workflow.Remove`) is refused while a rule, an approval process or a flow version that is active or has waiting actions uses it.
- The whole `Workflow` file (`workflow_destructive.go`) is refused while an approval process or such a flow version uses one of its messages. Its rules go with it; an active one refuses the delete, as today. For both, the deploy result says how many deliveries went.
- **Exception:** a deleted object (`metadata.deleteWorkflowTx`) and a `Workflow` file deployed for an object that doesn't exist (`metadeploy/workflow_rules.go`) aren't refused for a flow and report no number. Both go through `metadata.ClearWorkflowTx`. Deleting an object isn't refused for its flows today, and a flow can only use a message of its own triggering object (D98-14), so no record is left that could start it, unless the object is created again (G98-08). A path that is still waiting fails as it does today, because its flow no longer compiles without the object (`flow/schedule/paths.go`): the item keeps the error and is tried again like any other failed item.

Mark: assumed.

### D98-16 `EnterpriseUrl` and `PartnerUrl`

Both are the server's public URL with `/services/Soap/c/<apiVersion>/<org id>` and `/services/Soap/u/<apiVersion>/<org id>`. The form of both is *(assumed)*, also that the version always has a fraction (`65.0` for a message that says `65`). The enterprise endpoint doesn't exist yet (Plan 90).

Mark: documented: both elements exist (S2). Their form is assumed.

### D98-17 Limits

Queueing counts against no governor limit, as workflow tasks don't (D73-05).

Mark: assumed.

### D98-18 What a save queues

A rule queues one delivery per message, also when its immediate actions or the actions of one time trigger list the message twice. Two rules that use one message give two, and so do a rule's immediate actions and its time trigger. Whether a message can be sent is checked in the save, on the save's own catalog and with the check of the deploy (D98-13), not read from `runs`, which an older server may have left behind. A record that is deleted after its rule fired, such as by the automation of the rule's task, still sends its message, as one that is deleted before the delivery does (D98-02). One that is deleted earlier in the save fires no rule.

Mark: assumed.

### D98-19 Setup endpoints

`candidate/outboundMessages` lists the messages, shows one with its definition, its problems, the rules that use it and the flow versions that do and are active or have waiting actions (as in D98-15), sets its switch and downloads its WSDL. `candidate/outboundDeliveries` lists the waiting and the failed deliveries, retries one and deletes one. Every route needs Modify All Data, and without it the answer to any well-formed path is 403, whatever the query or the method.

- Whether a message can be sent is checked by the request's own catalog, not read from `runs`, for the reason in D98-18.
- A message whose object is gone or whose definition can't be read is listed as one that can't be sent, and its detail says why. A row without a definition, which an older server can leave behind (D98-04), is left out, and its id answers 404. Its deliveries stay listed.
- A message that can't be sent has no WSDL (409).
- A page holds 100 deliveries. Its cursor is the time and the id of the last row, not the row, because a delivery is often sent, and its row deleted, before the next page is read. A delivery whose save commits late can fall behind the cursor and shows after a reload.
- The message answers and the WSDL show the endpoint in full, also a token in it: whoever may turn a message on has to see where it goes. The delivery answers hold neither the endpoint nor a field value; of a failure they hold only the error of D98-11 and the HTTP status.

Mark: documented: Modify All Data for the page of the delivery status with its lists (S8), and that this page has Retry and Del (S4, S8; what a retry changes is in D98-10). That these two need the same permission is concluded from both pages, not said on either. For the messages, their switch and the WSDL it is assumed, and so is the rest.

## Open for the maintainer

- **The switch of D98-04.** The brief doesn't name it. Without it, an upgrade or
  an import would start calling outside systems by itself. Another way to hold
  messages back is possible.
- **Approval processes (G98-01).** S9 lists them among the users of outbound
  messages, the brief doesn't. They are left out here.

## Gaps

| ID | Gap |
|---|---|
| G98-01 | Approval processes and entitlement processes don't send outbound messages. |
| G98-02 | The profile permission Send Outbound Messages doesn't exist here, so an integration's own updates can trigger a new message (S3 warns about the loop; the permission is on S4). The switch of D98-04 stops one. |
| G98-03 | No client certificate (two-way TLS); certificates are checked against the system roots (G104-04). |
| G98-04 | `useDeadLetterQueue` has no effect; failures are always listed for 7 days. |
| G98-05 | No editor in Setup: messages come from a deploy. |
| G98-06 | The WSDL names no enterprise WSDL that exists here (Plan 90), and an `sObject` in it holds only the message's own fields. |
| G98-07 | Nothing observed: no authorized org. The list below is what an observation should check. |
| G98-08 | A deleted object takes its messages but leaves its flows, as today. When the object is created again without the message while such a flow stayed active, every save that would start the flow fails until the message is deployed or the flow is turned off (D98-14, D98-15). |
| G98-09 | The question before a message is turned on shows the endpoint, the fields and the user as they were when it opened. A deploy that changes them before the confirmation isn't noticed: the message goes on with the new ones. A deploy that isn't held doesn't ask for a message that is on either (D98-04). |

## Tests

These tests use synthetic data and listeners of their own. The plan's "Security
analysis and Review Focus", item by item:

| Item | Threat | Tests |
|---|---|---|
| 1 | A call to an inside address | `TestDeliveryUsesAddressRule`, `TestDeliveryFailures` (a redirect) (`internal/outbound`), beside the tests of the address rule in `internal/callout` |
| 2 | Data the sender may not see | `TestDeliveryAsIntegrationUser` (`internal/outbound`); `TestOutboundWorkerSenderAccess`, `TestOutboundWorkerSenderDeactivated` (`internal/platform`) |
| 3 | Data of another organization | `TestOutboundIsolation` (`internal/migration`); `TestOutboundMessageSnapshot` (`internal/metadata`); `TestClaimStaysInTenant` (`internal/outbound`) |
| 4 | Messages after an upgrade or an import | `TestOutboundUpgrade` (`internal/migration`); `TestHeldMessageQueuesNothing` (`internal/records`); `TestImportHoldsMessages` (`internal/platform`); `TestQueuedJobIsHeld`, `TestStoredMessageStaysOff`, `TestImportOfAnotherEndpointTurnsOff`, `TestRecreatedMessageStartsAnew` (`internal/metadeploy`) |
| 5 | Values that break the XML | `TestEnvelopeEscapes`, `TestEnvelopeRefusesWrongValue`, `TestEnvelopeRefusesMalformedID` (`internal/outbound`) |
| 6 | A hostile answer | `TestAckReader`, `TestDeliveryFailures` (a long answer) (`internal/outbound`) |
| 7 | A leak through errors | `TestDeliveryErrorsHideAnswer` (`internal/outbound`); `TestOutboundDeliveryAnswersHideEndpoint` (`internal/platform`) |
| 8 | Setup without rights | `TestOutboundMessagesSetup`, `TestOutboundDeliveriesSetup` (`internal/platform`) |
| 9 | Two workers | `TestClaimOnce`, `TestOneCallPerMessage`, `TestOpenSaveHidesNoMessage`, `TestOffMessageBlocksNone`, `TestSilentEndpointLetsOthersGo`, `TestLeaseLost`, `TestLostLeaseBacksOff`, `TestRenewReadsClockAfterLock` (`internal/outbound`) |

Other coverage:

| Area | Tests |
|---|---|
| Tables and catalog | `TestOutboundNameKey`, `TestOutboundChecks` (`internal/migration`); `TestOutboundMessageSnapshot` (`internal/metadata`) |
| Reading and checking the definition | `TestCheckOutbound`, `TestCheckOutboundReportsAllInOrder`, `TestOutboundFileAndRow`, `TestOutboundUnreadableElement`, `TestOutboundUnreadableRow`, `TestMergedOutboundMessages`, `TestMessageChange` (`internal/workflow`) |
| Deploy and delete | `TestOutboundFileChecks`, `TestOutboundUnsupportedField`, `TestCheckStoredMessages`, `TestIncompleteStoredMessageStopsNoDeploy`, `TestStaleResultStopsNoDeploy`, `TestOrphanedMessageRowGoes`, `TestDeletedFieldStopsMessage`, `TestCarriedMessageKeepsItsFields`, `TestIdleRuleStopsNoDeploy`, `TestLastRunnableActionIsKept`, `TestDeletedMessageTakesItsRows`, `TestUsedMessageIsNotDeleted`, `TestApprovalKeepsMessage`, `TestFlowKeepsMessage`, `TestFlowWithMessageOfOlderServer`, `TestRecreatedObjectHasNoMessages` (`internal/metadeploy`) |
| Dry run | `TestDryRunOutboundMessages` (`internal/dryrun`); `TestDryRunMessageAndFlow`, `TestDryRunChecksStoredMessage` (`internal/platform`) |
| Queue from rules | `TestWorkflowMessagesAreQueued`, `TestTimedMessageIsQueuedWhenDue`, `TestRefusedSaveQueuesNoMessage`, `TestQueueOutboundIsUndone`, `TestMessageOfADeletedRecordIsQueued`, `TestApprovalActionQueuesNoMessage` (`internal/records`); `TestCollectionsAllOrNoneQueuesNoMessage` (`internal/platform`) |
| Queue from flows | `TestOutboundMessageCompiles`, `TestOutboundMessageFingerprint`, `TestOutboundMessageRefusals`, `TestOutboundMessageRefusedInProcess` (`internal/flow`); `TestAfterSaveQueuesMessages`, `TestAfterSaveMessageAfterCopy`, `TestAfterSaveMessageOff`, `TestAfterSaveMessageMissing`, `TestCalloutAfterMessage` (`internal/flow/run`); `TestPathQueuesMessage`, `TestPathMessageOfDeletedObject` (`internal/flow/schedule`); `TestImportFlowSendsStoredMessage` (`internal/platform`) |
| Envelope and WSDL | `TestEnvelopeGolden`, `TestEnvelopeValues`, `TestEnvelopeLimits`, `TestWSDL`, `TestEnvelopeMatchesWSDL`, `TestAcceptanceSamples` (`internal/outbound`) |
| Delivery and retries | `TestDeliveryAcknowledged`, `TestDeliveryFailures`, `TestDeliveryLifetime`, `TestDeliveryBatches`, `TestDeliveryLimit`, `TestDeliveryInterrupted`, `TestDeliveryChangedMeanwhile`, `TestDeliveryErrorBeforeSend`, `TestDeliveryTooLarge`, `TestDeliveryWithoutDefinition`, `TestRehearsalSendsNothing`, `TestBackoff` (`internal/outbound`) |
| `serve` | `TestServeOutboundWorkersFlag`, `TestServeSendsOutboundMessages` (`cmd/salescompel`) |
| Setup page | `web/test/outbound-messages.test.ts`, `web/test/outbound-messages-api.test.ts`; the browser journey `web/test/outbound-messages.spec.ts` in en_US and iw |
| Client | `outbound-messages/deploy`, `wsdl`, `delivered`, `retry`, `retrieve` and `delete` with JSforce, in the `api` acceptance group |

Not tested against a real endpoint product: the listeners are our own.

## What an observation should check

Each line is `assumed` until an authorized org has shown it.

1. The HTTP headers, above all `SOAPAction` and `Content-Type`.
2. How an empty field is written, and the notification of a deleted record or of
   one that the "User to send as" can't see.
3. Which answers count as failed: another status, a fault, a redirect, `false`,
   no XML, another encoding than UTF-8.
4. The first retry interval and the steps up to 2 hours.
5. What the notification's own `Id` is, and whether it stays the same on a retry.
6. The WSDL's service, port and binding names.
7. The form of `EnterpriseUrl` and `PartnerUrl`, and the id prefixes.
8. The flow's `actionType` and `actionName`, an `SObjectRowId` input, and the
   scheduled and asynchronous paths.
9. An inactive or missing "User to send as", at deploy and at delivery.
10. Which field types can't be selected, and what a deploy says about them.
11. Which API versions a deploy accepts, and what it says about a message without
    `includeSessionId` or `protected`.
12. How the empty `SessionId` is written (here `xsi:nil`), the `xsi:type` of an
    `sObject` (here `sf:<Object>`), a double (here always with a fraction digit)
    and a date with a time (here UTC with milliseconds and `Z`).
13. Whether a message that a rule's actions list twice goes out once (D98-18).
14. Whether a record that the rule's own automation deletes in the same save still
    sends its message (D98-18).
15. Which record a flow's message goes out for after the flow has copied
    `$Record` into a new record (D98-14).
16. What a save returns when its flow's message is gone or can't be sent, and
    whether the element's fault connector is taken (D98-14).
17. Whether a callout may follow a message that is off, or one that was queued
    (D98-14).
