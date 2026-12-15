# Plan 52 — Outbound email from activities: design

Issue: [#59](https://github.com/occupysaas/salescompel/issues/59). Brief: [plan-52-activity-email.md](../../paths/plan-52-activity-email.md).

## Intent

A salesperson on a Contact, Lead, Account or Opportunity page writes an
email, sends it, and finds it in Activity History afterwards. Integrations
send the same email through the public REST action that Salesforce clients
already call, `emailSimple`. The mail goes out through an SMTP server that
the deployment configures. Without that configuration, sending is off.

The mail sender is a shared package. Plan 71 (Flow's Send Email action and
email alerts) and Plan 73 (Workflow email alerts) will send through it.

## Goals

- `POST /services/data/vXX.X/actions/standard/emailSimple` sends email and,
  with `logEmailOnSend`, logs it as an `EmailMessage` plus a completed Task,
  as observed below.
- `GET …/actions/standard` and `GET …/actions/standard/emailSimple`
  describe the action.
- `EmailMessage` and `EmailMessageRelation` exist in the catalog: describe,
  SOQL, REST read and delete, and REST create and draft-only update for
  `EmailMessage`, so integrations and later data loads can write email
  history.
- An "Email" action on record pages opens a compose dialog, sends through
  the same code path and shows the result in Activity History.
- A pluggable transport, SMTP first, off by default, configured per
  deployment.
- Sending is a write. It needs the new **Send Email** system permission
  (`PermissionsEmailSingle`) and, when logging, Task create access and read
  access to the records it logs against.
- A daily per-org single-email allowance, reported in `/limits` as
  `SingleEmail`.
- E2E: JSforce and browser journeys against a mail sink in CI.

## Non-goals (recorded gaps)

- Email templates (`emailTemplateId`), attachments (`attachmentId`,
  `attachmentIdCollection`), org-wide and workflow-user senders
  (`senderType` other than `CurrentUser`), threading tokens. Each refuses
  with a SalesCompel message (see "Refusals").
- Deliverability settings, bounce handling, open tracking, mass email,
  email-to-case and inbound email (roadmap §5, item 4).
- SOAP `sendEmail` and Apex `Messaging` (decided: `emailSimple` only).
- The Salesforce open-tracking image in logged `HtmlBody`.
- A Who picker on Account and Opportunity pages: the dialog takes typed
  addresses there, and the logged Task has no Who.

## Anti-goals

- An org believing an email was sent when it wasn't. A failed send never
  leaves a "sent" `EmailMessage` or Task behind.
- A deployment that sends mail nobody configured. Without transport
  settings, the action refuses and the UI hides the Email button.
- An open relay. Only authenticated users with Send Email can send, within
  the daily allowance.

## Observed behavior (Task 1, 2026-12-14)

The capture used the reference trial org as administrator, through public
v65.0 REST with the Salesforce CLI's `sf api request rest`. Recipients were
`example.com` addresses. All probe records were deleted afterwards. No IDs,
org identifiers or personal addresses are published. No restricted-user
session was available, so access rules for non-admin senders are from the
documentation, not observed.

| ID | Observed behavior |
| --- | --- |
| D52-01 | `GET /actions/standard/emailSimple` describes label "Send Email", type `EMAILSIMPLE`, category `Email`, `standard: true`, no outputs, and 20 inputs: `emailAddresses`, `emailAddressesArray` (maxOccurs 150), `ccRecipientAddressList`, `ccRecipientAddressCollection` (150), `bccRecipientAddressList`, `bccRecipientAddressCollection` (150), `senderType`, `senderAddress`, `emailSubject`, `emailBody` (TEXTAREA), `sendRichBody`, `useLineBreaks`, `emailTemplateId`, `attachmentId`, `attachmentIdCollection` (150), `recipientId`, `relatedRecordId` (ID), `logEmailOnSend`, `addThreadingTokenToBody`, `addThreadingTokenToSubject`. None is `required`. |
| D52-02 | The response is an array with one result per input, in order: `{actionName:"emailSimple", errors, expectedError:false, invocationId:null, isSuccess, outcome:null, outputValues:null, sortOrder:-1, version:1}`. `errors` is null on success, else `[{statusCode, message, fields:[]}]`. HTTP 200 when every input succeeds, 400 when any fails. In a mixed batch the successful inputs still send. `{"inputs":[]}` answers 200 `[]`. A body without `inputs` answers 400 `[{"errorCode":"BAD_REQUEST","message":"Invalid Request Body"}]`. |
| D52-03 | Recipients come only from the address inputs. `recipientId` alone, even a Contact with an email, fails: `EMAIL_NOT_PROCESSED_DUE_TO_PRIOR_ERROR`, "0 recipients". So does no address at all, and an Account as `recipientId`. |
| D52-04 | An invalid address fails with `EMAIL_NOT_PROCESSED_DUE_TO_PRIOR_ERROR`, "Probably Limit Exceeded or 0 recipients. Possible invalid email addresses: not-an-address". A comma list with spaces after the commas is accepted. |
| D52-05 | No subject: `REQUIRED_FIELD_MISSING`, "Because you didn't specify an Email Template ID, the Subject parameter is required." No body: the same with "the Body parameter is required." |
| D52-06 | Unknown input names are ignored. A string for a boolean input: `INVALID_ARGUMENT_TYPE`, "Unexpected data type for logEmailOnSend: expected boolean". |
| D52-07 | `senderType` "Nobody": `INVALID_ARGUMENT_TYPE`, "Invalid sender type: Nobody". `OrgWideEmailAddress` without an address: `INVALID_ARGUMENT_TYPE`, "Org-Wide Email provided is not valid. Please fix and try again." A missing template: `INVALID_INPUT`, "email template id not found: `<id>`". A missing attachment: `INVALID_CROSS_REFERENCE_KEY`, "invalid cross reference id". |
| D52-08 | Without `logEmailOnSend` nothing is recorded: no `EmailMessage`, no Task. |
| D52-09 | With `logEmailOnSend` an `EmailMessage` is created: `Status` "3" (Sent), `Incoming` false, `Subject` and `Name` the subject, `TextBody` the body, `HtmlBody` null, `FromName`/`FromAddress` the sending user's name and email, `ValidatedFromAddress` the user's email, `ToAddress`/`CcAddress`/`BccAddress` joined with "; " (null when empty), `MessageDate` the send time, `RelatedToId` the `relatedRecordId`, `ActivityId` the logged Task, `MessageIdentifier` = `ThreadIdentifier` a generated id (the reference uses `<…@sfdc.net>`; the candidate's `<32 hex digits@salescompel>` format is its own), `IsTracked`, `IsBounced`, `IsExternallyVisible`, `HasAttachment` false. |
| D52-10 | The logged Task: `Subject` "Email: `<subject>`", `Status` Completed, `TaskSubtype` Email, `Priority` Normal, `WhoId` the `recipientId`, `WhatId` the `relatedRecordId`, `AccountId` derived as in D40-07, `ActivityDate` the send date, `CompletedDateTime` the send time, `OwnerId` the sender, and `Description` `To: <to>\nCC: <cc>\nBCC: <bcc>\nAttachment: --none--\n\nSubject: <subject>\nBody:\n<text body>`. |
| D52-11 | Logged with neither `recipientId` nor `relatedRecordId`: the `EmailMessage` is created with `ActivityId` null, and no Task. |
| D52-12 | `EmailMessageRelation`: one `FromAddress` row (`RelationId` null, address the sender's), one `ToAddress`, `CcAddress` or `BccAddress` row per address. The To row whose address is the `recipientId` record's gets `RelationId` = that record and `RelationObjectType` its object. Other rows have `RelationId` null. |
| D52-13 | Lead `recipientId` with any `relatedRecordId`, logged: `UNKNOWN_EXCEPTION`, "WhatId is not available with saveAsActivity for sending emails to Leads." A `relatedRecordId` that can't be a Task What (a Contact): `UNKNOWN_EXCEPTION`, "SaveAsActivity is not allowed with whatId that is not supported as a task whatId." A missing `relatedRecordId`: `INVALID_CROSS_REFERENCE_KEY`, "invalid cross reference id". |
| D52-14 | `sendRichBody: true`: `HtmlBody` is the body wrapped in `<html>…</html>` (plus a tracking image), `TextBody` and the Task description the body without tags. |
| D52-15 | Deleting the Task keeps the `EmailMessage` and sets its `ActivityId` to null. Deleting the `EmailMessage` deletes its Task. Deleting the recipient Contact keeps the `EmailMessage`, clears the relation's `RelationId`, and keeps the email Task with `WhoId` null (a plain Task on that Contact is deleted, D40-10). Deleting the `RelatedToId` Account deletes the `EmailMessage`. |
| D52-16 | REST create of `EmailMessage` works. Without `Status` it is "5" (Draft). Updating a non-draft fails: `INSUFFICIENT_ACCESS_OR_READONLY`, "Can only be updated in the draft state". |
| D52-17 | `/limits` has `SingleEmail` (trial: Max 15) and `MassEmail`. `Remaining` went to -2. Past the limit a send fails with `EMAIL_NOT_PROCESSED_DUE_TO_PRIOR_ERROR`, "Probably Limit Exceeded or 0 recipients". |
| D52-18 | `EmailMessage` describe: the fields in the table under "Catalog", `Status` picklist 0 New, 1 Read, 2 Replied, 3 Sent, 4 Forwarded, 5 Draft. `EmailMessageRelation`: `EmailMessageId` (required), `RelationId` (Contact\|Lead\|User), `RelationType` (ToAddress, CcAddress, BccAddress, FromAddress, OtherAddress), `RelationAddress`, `RelationObjectType` (read-only). |

The `ToAddress` order for two addresses plus a `recipientId` put the
recipient's address last. One sample isn't enough to tell the rule; the
candidate keeps input order (gap G52-06).

## Approaches

**Delivery timing.**

1. *Send inside the logging transaction (chosen).* Validate, open the
   transaction, write `EmailMessage`, relations and Task, send over SMTP with
   a bounded timeout, then commit. A failed send rolls the log back, so no
   "sent" record exists for unsent mail (anti-goal). The cost: a transaction
   stays open for the SMTP exchange. The exchange gives up after 30 seconds,
   but the request's 15 second bound covers the whole `emailSimple` batch,
   so it usually ends first, and the inputs after it fail as not sent and
   uncharged. Until the send starts the transaction ends with the
   request; from then on it is detached, and the commit gets 10 seconds
   from the moment the send returns.
   A commit failure after a successful send leaves sent mail unlogged; that
   is rare and reported as "The email was sent, but it could not be
   logged.", with the allowance still charged.
2. *Transactional outbox with a background worker.* Records and an outbox row
   commit together and a worker delivers with retries. It never holds a
   transaction open over the network, but it adds a worker, retry state and a
   "queued" status that Salesforce's result doesn't expose, and a failed send
   becomes invisible to the caller. Too much for a Short plan. Plan 71 can
   add it if Flow needs queued sends.
3. *Send first, log after.* Simple, but a failed log leaves mail with no
   record, and a timeout leaves the caller unsure. Rejected.

**Mail sink for tests.** Unit and Go integration tests use an in-process
SMTP sink in `internal/mail/mailtest`. CI's acceptance journeys use the same
sink built as a small test command, so CI needs no third-party image. The
alternative, a Mailpit service container, is less code but adds an image to
CI. Builder's call if the in-repo sink proves awkward to wire.

## Design

### Transport (`internal/mail`)

- `type Message struct { FromName, FromAddress string; To, Cc, Bcc []string; Subject, Text, HTML string; MessageID string }`
- `type Sender interface { Send(ctx context.Context, m Message) error }`
- `SMTP` implementation with the standard library: `smtp://` uses STARTTLS
  when offered (required unless the URL says `?tls=none`, for local sinks),
  `smtps://` uses implicit TLS, optional user and password in the URL.
- A `Disabled` sender that reports sending is off. It is the default.
- Messages are built as RFC 5322 with a MIME `multipart/alternative` when
  there's HTML. Headers are encoded with `mime.QEncoding`. CR and LF in any
  header value are refused before sending.
- Configuration, read by `serve`: `SALESCOMPEL_SMTP_URL` (unset: off) and
  `SALESCOMPEL_SMTP_ENVELOPE_FROM` (optional envelope sender for relays that
  require their own domain; the `From` header stays the user). The password
  may come from `SALESCOMPEL_SMTP_PASSWORD` so it stays out of the URL. Start-up
  logs whether email is on, never the credentials.

### Catalog (`internal/metadata`)

`EmailMessage`, with the observed fields that SalesCompel can back:
`Id`, `ActivityId` (Task), `TextBody`, `HtmlBody` (131072), `Headers`,
`Subject` (3000), `Name` (read-only, the subject), `FromName`,
`FromAddress`, `ValidatedFromAddress`, `ToAddress`, `CcAddress`,
`BccAddress` (4000), `Incoming`, `HasAttachment` (read-only), `Status`
(picklist 0–5), `MessageDate`, `IsDeleted`, `ReplyToEmailMessageId`,
`IsExternallyVisible`, `MessageIdentifier`, `ThreadIdentifier`,
`ClientThreadIdentifier`, `IsClientManaged`, `RelatedToId` (polymorphic:
the observed targets that exist in the catalog, today Account, Campaign,
Opportunity and Product2; the action's `relatedRecordId` is further limited
to valid Task What targets, D52-13; a What target outside this list, such
as a Quote, logs the Task's `WhatId` and leaves `RelatedToId` null, an
unobserved candidate rule, G52-10), `IsTracked`,
`IsOpened`, `FirstOpenedDate`, `LastOpenedDate`, `IsBounced`, audit
fields. Omitted until their targets exist: `ParentId` (Case), `FromId`,
`EmailTemplateId`, `EmailRoutingAddressId`, `AutomationType`, `Source`
(gap G52-07). Child relationships `EmailMessageRelations` and, on Task,
none (the link is `EmailMessage.ActivityId`).

`EmailMessageRelation`: as D52-18.

`ValidatedFromAddress` is a picklist in Salesforce whose values are the
org's verified addresses. The candidate describes it as a picklist of the
sending user's address and is not restricted.

### Storage

One forward-only migration (its number taken at merge): `email_messages`
and `email_message_relations` tables with tenant keys like `tasks`;
indexes on `activity_id`, `related_to_id` and relation `relation_id`; a
`permissions_email_single` column on profiles and permission sets, true
for the standard profiles that Salesforce enables it on (System
Administrator, Standard User); a `daily_single_emails` org-default column
beside `daily_bulk_batches`, with usage counted the way Plan 48's daily
counters are. Upgrade test as every migration.

### Action (`internal/platform`, `internal/records`)

- Route: `actions/standard` (GET, list with the one action),
  `actions/standard/emailSimple` (GET describe, POST invoke). The describe
  JSON is the observed shape with SalesCompel-written descriptions (not the
  reference prose).
- Input parsing follows D52-02 and D52-06: unknown names ignored, type
  errors per input. Address inputs merge comma lists and collections,
  trimmed, at most 150 per field kind (to, cc, bcc).
- Validation order per input, matching the observations: input types →
  sender type → template/attachment refusals → subject → body → recipients
  and addresses; then transport off → Send Email permission → allowance →
  log targets (D52-13). The permission order is unobserved (G52-02).
- Each input runs on its own: its own transaction and send. Results keep
  input order (D52-02).
- Allowance: each address (to, cc and bcc) counts one toward
  `SingleEmail`; a send that would pass the max fails as D52-17 and counts
  nothing. Default max 5000 per day, set by `SALESCOMPEL_DAILY_SINGLE_EMAILS`
  like the other daily limits.
- Logging writes, in one transaction: the `EmailMessage` (D52-09), its
  relations (D52-12), and when `recipientId` or `relatedRecordId` is given,
  the Task (D52-10) through the normal Task write path, so Who/What
  checks, account derivation (D40-07) and Plan 40's lock order apply.
  Then the SMTP send, then commit.
- The `Description` uses the text body; with `sendRichBody` the text body
  is the HTML with tags removed and entities decoded (D52-14). `HtmlBody`
  is `<html>` + body + `</html>` without a tracking image (G52-04).

### EmailMessage writes and cascades

- REST create: `Status` defaults to "5"; the creator owns it for access.
- Update: refused unless the stored `Status` is "5" (D52-16).
- Delete of an `EmailMessage` deletes its Task (D52-15).
- Delete of a Task sets `ActivityId` null on its `EmailMessage`.
- Delete of a Contact or Lead: email Tasks (those an `EmailMessage` points
  to) are kept with `WhoId` null instead of the D40-10 cascade, and
  `EmailMessageRelation.RelationId` is cleared.
- Delete of the `RelatedToId` record deletes the `EmailMessage`, into the
  recycle bin with it.
- Lock order: Plan 40's table gains the email objects with the Task locked
  before the `EmailMessage`. (The first draft said the reverse; tests
  reproduced deadlocks with it, see the compat record's "Locking".) An
  `EmailMessage` delete locks its `RelatedToId` record `FOR KEY SHARE`, then
  its Task, then itself. A Contact or Lead delete takes the person's Events
  and Tasks and no email lock. The builder extends the lock-order tests for
  Contact delete against a logged email.

### Access

- Sending needs API access as any request, plus Send Email. Without it:
  `INSUFFICIENT_ACCESS`, SalesCompel wording "You don't have permission to
  send email." (G52-02: unobserved).
- Logging needs Task create and read access to `recipientId` and
  `relatedRecordId` records, checked as a Task create.
- Transport off: every input fails with `UNKNOWN_EXCEPTION`, "Email sending
  is not turned on for this SalesCompel deployment." (SalesCompel wording).
- `EmailMessage` read: whoever can read its Task; without a Task, its
  creator and users with View All Data. `EmailMessageRelation` follows its
  `EmailMessage`. Writes need edit on the same.

### Refusals (SalesCompel wording)

| Input | Result |
| --- | --- |
| `emailTemplateId` | `INVALID_INPUT`, "Email templates aren't supported yet." |
| `attachmentId`, `attachmentIdCollection` | `INVALID_INPUT`, "Email attachments aren't supported yet." |
| `senderType` `DefaultWorkflowUser` or `OrgWideEmailAddress` | `INVALID_ARGUMENT_TYPE`, "Only the CurrentUser sender type is supported." |
| `addThreadingTokenToBody` or `…Subject` true | `INVALID_INPUT`, "Email threading tokens aren't supported yet." |
| An unknown `senderType` | as D52-07 |

### API description

`api/candidate-openapi.yaml` gains the three action paths and the two
objects' schemas, with `x-source` provenance pointing at this capture and
traffic validation as the other endpoints have.

### Web app (`web/src`)

- The Open Activities panel's action row gains **Email** next to Task, Call
  and Event, when the session says email is on and the user has Send
  Email. The session's existing capability data carries one more flag.
- It opens a modal dialog (rules in `docs/ui-ux.md`): To, Cc, Bcc, Subject,
  Body (plain text). On a Contact or Lead page, To starts with the record's
  email and the send uses `recipientId` = the record; elsewhere To starts
  empty and the send uses `relatedRecordId` = the record. Logging is always
  on.
- Send posts to `emailSimple`. Errors show inside the dialog. Success closes
  it and reloads Activity History, where the email Task appears.
- Strings in every catalog (en_US, de, fr, pt_BR, iw), as Plan 55 requires.

### Tests

- `internal/mail`: message building, header injection refusal, STARTTLS and
  implicit TLS against the in-process sink, disabled sender.
- Platform: each D-row with the sink, the refusals, the allowance,
  permissions, tenant isolation, cascades and lock order.
- JSforce acceptance: describe, send logged and unlogged, mixed batch,
  query `EmailMessage`, relations and Task, delete cascades, mail received
  by the sink.
- Browser: compose from a Contact, see the email in Activity History and in
  the sink, in English and Hebrew.

### Documentation

`docs/compat/plan-52-activity-email.md` (decisions, gaps, operator guide for
SMTP), the paths README note, and the operator docs' configuration list.

## Gaps

| ID | Gap |
| --- | --- |
| G52-01 | Templates, attachments, org-wide and workflow-user senders, threading tokens (refused, see "Refusals"). |
| G52-02 | Restricted-user behavior: Send Email permission errors and `EmailMessage` access are from the documentation, unobserved. |
| G52-03 | Bounces, open tracking, deliverability levels; `IsBounced`, `IsOpened` are stored and never set by the candidate. |
| G52-04 | No tracking image in `HtmlBody`. |
| G52-05 | No queued delivery or retries; SMTP failure fails the input. |
| G52-06 | `ToAddress` keeps input order; the reference moved the recipient's address last in one sample. |
| G52-07 | `EmailMessage` fields whose targets don't exist (`ParentId`, `FromId`, `EmailTemplateId`, `EmailRoutingAddressId`, `AutomationType`, `Source`). |
| G52-08 | No Who picker in the dialog on Account and Opportunity pages. |
| G52-09 | `MassEmail` limit and SOAP `sendEmail`. |
| G52-10 | `RelatedToId` stays null when `relatedRecordId` is a Task What target that `EmailMessage.RelatedToId` doesn't list. Reference behavior unobserved. |
| G52-11 | A Contact deleted through a cascade from an Account delete still bins its email Tasks, unlike a direct Contact delete, which keeps them with `WhoId` null (D52-15). |
| G52-12 | The compose dialog shows the server's English message. It isn't translated; Plan 59 owns that. |
| G52-13 | The web app reads the email settings once and keeps them for the whole browser session. A change to the transport or to the user's permission shows after a reload. The server still refuses a send that is no longer allowed. |

## Constraints

- No source file over 500 lines; signed-off commits; migration number at
  merge.
- Clean-room: describe text and error messages here are observed wire
  facts; action descriptions in the candidate are our own wording.
- No timing assertions in tests; the SMTP timeout is a deadline only a hang
  reaches.

## Left to the builder

- File split inside `internal/platform` and `internal/records`.
- How the in-repo sink is started by the acceptance script.
- Exact allowance bookkeeping, reusing the existing daily counters.

## Calls made in this design

- Send inside the logging transaction (Approaches).
- `EmailMessage` is writable over REST with the draft rule, so loads and
  integrations can store email history.
- A Send Email permission and a daily allowance, against open-relay abuse.
- SalesCompel wording for the refusals and for "transport off".
- In-repo SMTP sink instead of a CI service image.
