# Plan 52 activity email compatibility record

Implemented on `plan-52-activity-email`. Candidate acceptance runs in CI on the pull request; this record does not claim it merged.

## Reference capture, 2026-12-14

The capture used the reference trial org as administrator, through public v65.0 REST with the Salesforce CLI's `sf api request rest`. Recipients were `example.com` addresses. All probe records were deleted afterwards. No IDs, org identifiers or personal addresses are published.

No restricted-user session was available, so access rules for non-admin senders are from the documentation, not observed.

## Changelog review

Pending. No release-note review was performed in this capture.

## Decisions

| ID | Basis | Observed behavior | Candidate evidence |
| --- | --- | --- | --- |
| D52-01 | observed | `GET /actions/standard/emailSimple` describes label "Send Email", type `EMAILSIMPLE`, category `Email`, `standard: true`, no outputs, and 20 inputs: `emailAddresses`, `emailAddressesArray` (maxOccurs 150), `ccRecipientAddressList`, `ccRecipientAddressCollection` (150), `bccRecipientAddressList`, `bccRecipientAddressCollection` (150), `senderType`, `senderAddress`, `emailSubject`, `emailBody` (TEXTAREA), `sendRichBody`, `useLineBreaks`, `emailTemplateId`, `attachmentId`, `attachmentIdCollection` (150), `recipientId`, `relatedRecordId` (ID), `logEmailOnSend`, `addThreadingTokenToBody`, `addThreadingTokenToSubject`. None is `required`. | [TestEmailSimpleDescribe](../../internal/platform/email_simple_http_test.go) |
| D52-02 | observed | The response is an array with one result per input, in order: `{actionName:"emailSimple", errors, expectedError:false, invocationId:null, isSuccess, outcome:null, outputValues:null, sortOrder:-1, version:1}`. `errors` is null on success, else `[{statusCode, message, fields:[]}]`. HTTP 200 when every input succeeds, 400 when any fails. In a mixed batch the successful inputs still send. `{"inputs":[]}` answers 200 `[]`. A body without `inputs` answers 400 `[{"errorCode":"BAD_REQUEST","message":"Invalid Request Body"}]`. | [TestEmailSimpleResultShape](../../internal/platform/email_simple_http_test.go), [TestEmailSimpleMixedBatch](../../internal/platform/email_simple_http_test.go), [TestEmailSimpleEmptyInputs](../../internal/platform/email_simple_http_test.go), [TestEmailSimpleNoInputsKey](../../internal/platform/email_simple_http_test.go) |
| D52-03 | observed | Recipients come only from the address inputs. `recipientId` alone, even a Contact with an email, fails: `EMAIL_NOT_PROCESSED_DUE_TO_PRIOR_ERROR`, "0 recipients". So does no address at all, and an Account as `recipientId`. | [TestParseEmailInputRules](../../internal/platform/email_inputs_test.go) |
| D52-04 | observed | An invalid address fails with `EMAIL_NOT_PROCESSED_DUE_TO_PRIOR_ERROR`, "Probably Limit Exceeded or 0 recipients. Possible invalid email addresses: not-an-address". A comma list with spaces after the commas is accepted. | [TestParseEmailInputRules](../../internal/platform/email_inputs_test.go), [TestParseCommaListWithSpaces](../../internal/platform/email_inputs_test.go) |
| D52-05 | observed | No subject: `REQUIRED_FIELD_MISSING`, "Because you didn't specify an Email Template ID, the Subject parameter is required." No body: the same with "the Body parameter is required." | [TestParseEmailInputRules](../../internal/platform/email_inputs_test.go) |
| D52-06 | observed | Unknown input names are ignored. A string for a boolean input: `INVALID_ARGUMENT_TYPE`, "Unexpected data type for logEmailOnSend: expected boolean". | [TestParseEmailInputIgnoresUnknownAndReadsAll](../../internal/platform/email_inputs_test.go), [TestParseEmailInputRules](../../internal/platform/email_inputs_test.go) |
| D52-07 | observed | `senderType` "Nobody": `INVALID_ARGUMENT_TYPE`, "Invalid sender type: Nobody". `OrgWideEmailAddress` without an address: `INVALID_ARGUMENT_TYPE`, "Org-Wide Email provided is not valid. Please fix and try again." A missing template: `INVALID_INPUT`, "email template id not found: `<id>`". A missing attachment: `INVALID_CROSS_REFERENCE_KEY`, "invalid cross reference id". | [TestParseEmailInputRules](../../internal/platform/email_inputs_test.go) |
| D52-08 | observed | Without `logEmailOnSend` nothing is recorded: no `EmailMessage`, no Task. | [TestEmailSimpleNotLoggedLeavesNothing](../../internal/platform/email_simple_test.go) |
| D52-09 | observed | With `logEmailOnSend` an `EmailMessage` is created: `Status` "3" (Sent), `Incoming` false, `Subject` and `Name` the subject, `TextBody` the body, `HtmlBody` null, `FromName`/`FromAddress` the sending user's name and email, `ValidatedFromAddress` the user's email, `ToAddress`/`CcAddress`/`BccAddress` joined with "; " (null when empty), `MessageDate` the send time, `RelatedToId` the `relatedRecordId`, `ActivityId` the logged Task, `MessageIdentifier` = `ThreadIdentifier` a generated id (the reference uses `<…@sfdc.net>`; the candidate's `<32 hex digits@salescompel>` format is its own), `IsTracked`, `IsBounced`, `IsExternallyVisible`, `HasAttachment` false. | [TestEmailSimpleLoggedContactAccount](../../internal/platform/email_simple_test.go) |
| D52-10 | observed | The logged Task: `Subject` "Email: `<subject>`", `Status` Completed, `TaskSubtype` Email, `Priority` Normal, `WhoId` the `recipientId`, `WhatId` the `relatedRecordId`, `AccountId` derived as in D40-07, `ActivityDate` the send date, `CompletedDateTime` the send time, `OwnerId` the sender, and `Description` `To: <to>\nCC: <cc>\nBCC: <bcc>\nAttachment: --none--\n\nSubject: <subject>\nBody:\n<text body>`. | [TestEmailSimpleLoggedContactAccount](../../internal/platform/email_simple_test.go) |
| D52-11 | observed | Logged with neither `recipientId` nor `relatedRecordId`: the `EmailMessage` is created with `ActivityId` null, and no Task. | [TestEmailSimpleLogNoTargets](../../internal/platform/email_simple_test.go) |
| D52-12 | observed | `EmailMessageRelation`: one `FromAddress` row (`RelationId` null, address the sender's), one `ToAddress`, `CcAddress` or `BccAddress` row per address. The To row whose address is the `recipientId` record's gets `RelationId` = that record and `RelationObjectType` its object. Other rows have `RelationId` null. | [TestEmailSimpleLoggedContactAccount](../../internal/platform/email_simple_test.go), [TestEmailSimpleCcBccRelations](../../internal/platform/email_simple_test.go) |
| D52-13 | observed | Lead `recipientId` with any `relatedRecordId`, logged: `UNKNOWN_EXCEPTION`, "WhatId is not available with saveAsActivity for sending emails to Leads." A `relatedRecordId` that can't be a Task What (a Contact): `UNKNOWN_EXCEPTION`, "SaveAsActivity is not allowed with whatId that is not supported as a task whatId." A missing `relatedRecordId`: `INVALID_CROSS_REFERENCE_KEY`, "invalid cross reference id". | [TestEmailSimpleLeadWithRelatedRefused](../../internal/platform/email_simple_test.go), [TestEmailSimpleContactAsRelatedRefused](../../internal/platform/email_simple_test.go), [TestEmailSimpleMissingRelated](../../internal/platform/email_simple_test.go) |
| D52-14 | observed | `sendRichBody: true`: `HtmlBody` is the body wrapped in `<html>…</html>` (plus a tracking image), `TextBody` and the Task description the body without tags. | [TestEmailSimpleRichBody](../../internal/platform/email_simple_test.go) |
| D52-15 | observed | Deleting the Task keeps the `EmailMessage` and sets its `ActivityId` to null. Deleting the `EmailMessage` deletes its Task. Deleting the recipient Contact keeps the `EmailMessage`, clears the relation's `RelationId`, and keeps the email Task with `WhoId` null (a plain Task on that Contact is deleted, D40-10). Deleting the `RelatedToId` Account deletes the `EmailMessage`. | [TestDeleteTaskClearsActivityId](../../internal/platform/email_cascade_test.go), [TestDeleteEmailMessageBinsTask](../../internal/platform/email_cascade_test.go), [TestDeleteContactKeepsEmailTask](../../internal/platform/email_cascade_test.go), [TestDeleteLeadKeepsEmailTask](../../internal/platform/email_cascade_test.go), [TestDeleteRelatedAccountBinsEmail](../../internal/platform/email_cascade_test.go) |
| D52-16 | observed | REST create of `EmailMessage` works. Without `Status` it is "5" (Draft). Updating a non-draft fails: `INSUFFICIENT_ACCESS_OR_READONLY`, "Can only be updated in the draft state". | [TestEmailMessageDraftDefault](../../internal/platform/email_message_rules_test.go), [TestEmailMessageSentNotEditable](../../internal/platform/email_message_rules_test.go), [TestEmailMessageDraftEditable](../../internal/platform/email_message_rules_test.go) |
| D52-17 | observed | `/limits` has `SingleEmail` (trial: Max 15) and `MassEmail`. `Remaining` went to -2. Past the limit a send fails with `EMAIL_NOT_PROCESSED_DUE_TO_PRIOR_ERROR`, "Probably Limit Exceeded or 0 recipients". | [TestEmailAllowanceStopsAtMax](../../internal/platform/email_usage_test.go), [TestLimitsSingleEmail](../../internal/platform/email_usage_test.go) |
| D52-18 | observed | `EmailMessage` describe: the fields listed in the design spec's "Catalog" section, `Status` picklist 0 New, 1 Read, 2 Replied, 3 Sent, 4 Forwarded, 5 Draft. `EmailMessageRelation`: `EmailMessageId` (required), `RelationId` (Contact\|Lead\|User), `RelationType` (ToAddress, CcAddress, BccAddress, FromAddress, OtherAddress), `RelationAddress`, `RelationObjectType` (read-only). | [TestEmailCatalogMatchesPhysicalColumns](../../internal/platform/email_catalog_test.go), [TestEmailRelationObjectType](../../internal/platform/email_message_rules_test.go) |

The `ToAddress` order for two addresses plus a `recipientId` put the recipient's address last. One sample isn't enough to tell the rule; the candidate keeps input order (gap G52-06).

## Known gaps

| ID | Gap |
| --- | --- |
| G52-01 | Org-wide and workflow-user senders, threading tokens (refused, see "Refusals"). Templates and attachments: closed by [Plan 79](plan-79-email-templates.md). |
| G52-02 | Restricted-user behavior: Send Email permission errors and `EmailMessage` access are from the documentation, unobserved. |
| G52-03 | Open tracking: `IsOpened` is stored and never set by the candidate. Bounces and deliverability levels: closed by [Plan 80](plan-80-email-deliverability.md). Every send passes the org's email access level (`none`, `system`, `all`). With a bounce mailbox set up, a bounce sets `IsBounced` on the logged email, and a hard bounce sets `EmailBouncedDate` and `EmailBouncedReason` on the Contact or Lead. Still open there: bounces of mail with several recipients and of flow mail (G80-05); `emailSimple` doesn't refuse a bounced or opted-out address (G80-06). |
| G52-04 | No tracking image in `HtmlBody`. |
| G52-05 | No queued delivery or retries for the REST action; SMTP failure fails the input. A flow's Send Email action queues its mail and retries it ([Plan 71](plan-71-subflows-actions.md)). |
| G52-06 | `ToAddress` keeps input order; the reference moved the recipient's address last in one sample. |
| G52-07 | `EmailMessage` fields whose targets don't exist (`ParentId`, `FromId`, `EmailTemplateId`, `EmailRoutingAddressId`, `AutomationType`, `Source`). |
| G52-08 | No Who picker in the dialog on Account and Opportunity pages. |
| G52-09 | SOAP `sendEmail`. The `MassEmail` limit: closed by [Plan 80](plan-80-email-deliverability.md). List email, sent to Contacts or Leads chosen in a list view, counts against 5,000 addresses per UTC day, reported in `/limits` apart from `SingleEmail`. Still open there: no `ListEmail` objects (G80-11), no separate list or mass email permission (G80-12), no whole list view or campaign as the source and no schedule or draft (G80-13). |
| G52-10 | `RelatedToId` stays null when `relatedRecordId` is a Task What target that `EmailMessage.RelatedToId` doesn't list. Reference behavior unobserved. |
| G52-11 | A Contact deleted through a cascade from an Account delete still bins its email Tasks, unlike a direct Contact delete, which keeps them with `WhoId` null (D52-15). |
| G52-12 | The compose dialog shows the server's English message. It isn't translated; Plan 59 owns that. |
| G52-13 | The web app reads the email settings once and keeps them for the whole browser session. A change to the transport or to the user's permission shows after a reload. The server still refuses a send that is no longer allowed. |

G52-01 is closed for templates and attachments by [Plan 79](plan-79-email-templates.md); org-wide and workflow-user senders, threading tokens and `EmailMessage.EmailTemplateId` stay open.

SalesCompel supplies the wording for these messages. Each is ours and unobserved in the reference; the first four replace behavior the reference doesn't have:

- Sender types `DefaultWorkflowUser` and `OrgWideEmailAddress` (`INVALID_ARGUMENT_TYPE`): `Only the CurrentUser sender type is supported.`
- Any other sender type (`INVALID_ARGUMENT_TYPE`): `Invalid sender type: <value>`, the reference's observed wording (D52-07) applied to every unknown value.
- Threading tokens (`INVALID_INPUT`): `Email threading tokens aren't supported yet.`
- Missing Send Email permission (`INSUFFICIENT_ACCESS`): `You don't have permission to send email.`
- Sending turned off (`UNKNOWN_EXCEPTION`): `Email sending is not turned on for this SalesCompel deployment.`
- Transport failure, including a refused or unreachable relay (`UNKNOWN_EXCEPTION`): `The email could not be sent.` The transport's own error text is never returned.
- More than 150 addresses in To, Cc or Bcc (`INVALID_INPUT`): `You can send an email to at most 150 addresses in each of To, Cc and Bcc.`
- Daily allowance used up (`EMAIL_NOT_PROCESSED_DUE_TO_PRIOR_ERROR`): `Probably Limit Exceeded or 0 recipients`, as observed (D52-17).

Replaced by Plan 79: this list first held two more refusals (`INVALID_INPUT`), `Email templates aren't supported yet.` and `Email attachments aren't supported yet.` Templates and attachments now send; their messages are in the [Plan 79 record](plan-79-email-templates.md#decisions) (D79-05, D79-06, D79-11, D79-12).

Other SalesCompel choices with no reference observation:

- A subject with a CR or LF is refused with `INVALID_INPUT`, `The email subject can't contain line breaks.` It stops header injection.
- A field over its length limit fails the input. Nothing that is sent is truncated, except a merged template subject, which Plan 79 cuts to 230 characters (D79-04). The logged copy of any email is cut to the length of the fields that hold it, without a marker (D79-13).
- `senderType` of `""` is accepted and means CurrentUser.
- `useLineBreaks` and `senderAddress` are accepted and ignored. A flow that sets `senderAddress` is refused at activation (Plan 71).
- The `EmailMessage.ReplyToEmailMessageId` label is "Email Message ID".
- The `GET /actions` index (a link to `actions/standard`) and the `GET /actions/standard` list of the one action, `emailSimple`, are our own shape.
- Deleting an `EmailMessage` whose Task another email also names keeps the Task.
- A concurrent change to an email's links during its delete answers 409 `UNABLE_TO_LOCK_ROW`.

Behavior worth knowing:

- The daily allowance is charged per address: To, Cc and Bcc each count, so one input with three addresses costs three. It is the `SingleEmail` entry of `/limits`. Mail from a flow's Send Email action counts too; flow error emails don't (Plan 71).
- The candidate's OpenAPI input schema for `emailSimple` is closed (`additionalProperties: false`), although the server ignores unknown input names (D52-06). The schema description says so.
- `sendRichBody` builds the text body with a simple tag stripper: any `<` starts a tag that ends at the next `>`, `<br>` and `<p>` don't become line breaks, and the text inside `<script>` and `<style>` is kept. The same text goes into the Task description.
- The compose dialog shows the server's English message (G52-12).

## Access

`EmailMessage` access follows its Task: whoever can read the Task can read the message, and an edit or delete needs Edit on the Task. A message with no Task is visible to its creator and to users with View All Data. `EmailMessageRelation` follows its `EmailMessage`, and creating a relation needs Edit on its `EmailMessage`. Sending needs the Send Email permission as well as API access (G52-02: unobserved).

## Operator guide

Outbound email is off until the deployment names a mail relay. All settings are environment variables read at start-up.

| Variable | Meaning |
| --- | --- |
| `SALESCOMPEL_SMTP_URL` | The relay. `smtp://host:port` requires STARTTLS (default port 587) and refuses a relay that doesn't offer it; add `?tls=none` to allow plain text, for a local relay or a test sink. `smtps://host:port` uses implicit TLS (default port 465). The user name goes in the URL: `smtp://user@mail.example.com:587`. Unset means email is off. |
| `SALESCOMPEL_SMTP_PASSWORD` | The password for that user. A password in the URL is used only when this is empty. |
| `SALESCOMPEL_SMTP_ENVELOPE_FROM` | Optional. The envelope sender (bounce address) to use in place of the sending user's address. The `From` header stays the user's. |
| `SALESCOMPEL_DAILY_SINGLE_EMAILS` | The tenant's daily allowance, set with `salescompel org set` (default 5000; `default` restores it). It counts addresses, not messages, over a UTC day. |

A malformed URL stops start-up with `SALESCOMPEL_SMTP_URL is not a valid smtp:// or smtps:// URL`, and an envelope sender that isn't a bare address with `SALESCOMPEL_SMTP_ENVELOPE_FROM is not a valid email address`. The URL, user and password are never logged.

Time limits: every API request has a 15 second bound, and it covers the whole `emailSimple` batch, not each input. A long batch or a slow relay can spend it; the inputs after that fail with `The email could not be sent.` and aren't charged, so send large batches in smaller calls. Within the bound, one SMTP exchange gives up after at most 30 seconds, so in practice the request bound ends it first. An email with more than 3 MiB of attachments is queued instead and sent by a mail worker ([Plan 79, "Operator note"](plan-79-email-templates.md#operator-note)).

A failed send logs one line, `email: send failed: <category>`, where the category names the step and, when the relay answered, only its reply code: for example `cannot connect`, `TLS handshake failed`, `STARTTLS not offered`, `STARTTLS failed`, `authentication failed (535)` or `recipient refused (550)`. The line never holds addresses, the relay's host, credentials or the relay's reply text.

Who may send: a user needs the Send Email system permission (`PermissionsEmailSingle`), which the System Administrator and Standard User profiles have (Read Only doesn't; a permission set can grant it), on top of the usual API or web access. Granting it is a normal profile or permission-set change.

What "off" looks like:

- The start-up log has the line `email: off`. With a relay it reads `email: on (SMTP)`.
- The Email button doesn't appear on record pages. It also stays hidden for a user without the permission.
- A call to `emailSimple` fails each input with `UNKNOWN_EXCEPTION`, `Email sending is not turned on for this SalesCompel deployment.` The allowance isn't charged.

## Design cost

The SMTP send runs inside the transaction that writes the log, so a failed send leaves no log and a log never describes mail that didn't go out. Every record transaction holds the global catalog lock in shared mode, so a slow relay, bounded by the request's 15 second bound (the send's own deadline is 30 seconds), can delay a metadata change, and the record transactions queued behind that change. A relay that is slow rather than down is the case to watch. Until the send starts, the transaction ends with the request. From the send on it is detached, so a client that leaves after the send doesn't undo the log, and the commit gets 10 seconds from the moment the send returns, however long the relay took. A send that succeeds but whose commit then fails stays counted against the allowance and fails the input with `UNKNOWN_EXCEPTION`, `The email was sent, but it could not be logged.`, so the caller knows not to retry it.

## Locking

Plan 40's lock order gains the email objects with the Task first, then the EmailMessage, in every path that holds both. The design draft said the reverse. Tests reproduced deadlocks with that order against Plan 40's Task delete, Contact delete and What-parent cascades, all of which already take the Task before the message.

| Write path | Order of first acquisition |
| --- | --- |
| EmailMessage delete | The `RelatedToId` record `FOR KEY SHARE` → its Task `FOR UPDATE` → the message `FOR UPDATE`. If the message's Task or `RelatedToId` changed while it waited, 409 `UNABLE_TO_LOCK_ROW`. |
| Contact or Lead delete | The person's Events, then Tasks, by ID `FOR UPDATE`. It takes no email lock; email Tasks are kept with `WhoId` null. |
| Task delete | Task, then the messages that name it, through the cascade and the `ActivityId` foreign key. |

[Email lock-order tests](../../internal/platform/email_lock_order_test.go) run the EmailMessage delete against Task, Account, Contact and Campaign deletes.

## Acceptance

The JSforce and browser journeys run against an in-repo mail sink in CI, on the pull request. Results are recorded there, not here.
