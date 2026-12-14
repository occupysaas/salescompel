# Plan 52 activity email compatibility record

Implemented on `plan-52-activity-email`. Candidate acceptance is pending CI.

## Reference capture, 2026-12-14

The capture used the reference trial org as administrator, through public v65.0 REST with the Salesforce CLI's `sf api request rest`. Recipients were `example.com` addresses. All probe records were deleted afterwards. No IDs, org identifiers or personal addresses are published.

No restricted-user session was available, so access rules for non-admin senders are from the documentation, not observed.

## Changelog review

Pending. No release-note review was performed in this capture.

## Decisions

| ID | Basis | Observed behavior | Candidate evidence |
| --- | --- | --- | --- |
| D52-01 | observed | `GET /actions/standard/emailSimple` describes label "Send Email", type `EMAILSIMPLE`, category `Email`, `standard: true`, no outputs, and 20 inputs: `emailAddresses`, `emailAddressesArray` (maxOccurs 150), `ccRecipientAddressList`, `ccRecipientAddressCollection` (150), `bccRecipientAddressList`, `bccRecipientAddressCollection` (150), `senderType`, `senderAddress`, `emailSubject`, `emailBody` (TEXTAREA), `sendRichBody`, `useLineBreaks`, `emailTemplateId`, `attachmentId`, `attachmentIdCollection` (150), `recipientId`, `relatedRecordId` (ID), `logEmailOnSend`, `addThreadingTokenToBody`, `addThreadingTokenToSubject`. None is `required`. | pending |
| D52-02 | observed | The response is an array with one result per input, in order: `{actionName:"emailSimple", errors, expectedError:false, invocationId:null, isSuccess, outcome:null, outputValues:null, sortOrder:-1, version:1}`. `errors` is null on success, else `[{statusCode, message, fields:[]}]`. HTTP 200 when every input succeeds, 400 when any fails. In a mixed batch the successful inputs still send. `{"inputs":[]}` answers 200 `[]`. A body without `inputs` answers 400 `[{"errorCode":"BAD_REQUEST","message":"Invalid Request Body"}]`. | pending |
| D52-03 | observed | Recipients come only from the address inputs. `recipientId` alone, even a Contact with an email, fails: `EMAIL_NOT_PROCESSED_DUE_TO_PRIOR_ERROR`, "0 recipients". So does no address at all, and an Account as `recipientId`. | pending |
| D52-04 | observed | An invalid address fails with `EMAIL_NOT_PROCESSED_DUE_TO_PRIOR_ERROR`, "Probably Limit Exceeded or 0 recipients. Possible invalid email addresses: not-an-address". A comma list with spaces after the commas is accepted. | pending |
| D52-05 | observed | No subject: `REQUIRED_FIELD_MISSING`, "Because you didn't specify an Email Template ID, the Subject parameter is required." No body: the same with "the Body parameter is required." | pending |
| D52-06 | observed | Unknown input names are ignored. A string for a boolean input: `INVALID_ARGUMENT_TYPE`, "Unexpected data type for logEmailOnSend: expected boolean". | pending |
| D52-07 | observed | `senderType` "Nobody": `INVALID_ARGUMENT_TYPE`, "Invalid sender type: Nobody". `OrgWideEmailAddress` without an address: `INVALID_ARGUMENT_TYPE`, "Org-Wide Email provided is not valid. Please fix and try again." A missing template: `INVALID_INPUT`, "email template id not found: `<id>`". A missing attachment: `INVALID_CROSS_REFERENCE_KEY`, "invalid cross reference id". | pending |
| D52-08 | observed | Without `logEmailOnSend` nothing is recorded: no `EmailMessage`, no Task. | pending |
| D52-09 | observed | With `logEmailOnSend` an `EmailMessage` is created: `Status` "3" (Sent), `Incoming` false, `Subject` and `Name` the subject, `TextBody` the body, `HtmlBody` null, `FromName`/`FromAddress` the sending user's name and email, `ValidatedFromAddress` the user's email, `ToAddress`/`CcAddress`/`BccAddress` joined with "; " (null when empty), `MessageDate` the send time, `RelatedToId` the `relatedRecordId`, `ActivityId` the logged Task, `MessageIdentifier` = `ThreadIdentifier` a generated `<…@sfdc.net>` id, `IsTracked`, `IsBounced`, `IsExternallyVisible`, `HasAttachment` false. | pending |
| D52-10 | observed | The logged Task: `Subject` "Email: `<subject>`", `Status` Completed, `TaskSubtype` Email, `Priority` Normal, `WhoId` the `recipientId`, `WhatId` the `relatedRecordId`, `AccountId` derived as in D40-07, `ActivityDate` the send date, `CompletedDateTime` the send time, `OwnerId` the sender, and `Description` `To: <to>\nCC: <cc>\nBCC: <bcc>\nAttachment: --none--\n\nSubject: <subject>\nBody:\n<text body>`. | pending |
| D52-11 | observed | Logged with neither `recipientId` nor `relatedRecordId`: the `EmailMessage` is created with `ActivityId` null, and no Task. | pending |
| D52-12 | observed | `EmailMessageRelation`: one `FromAddress` row (`RelationId` null, address the sender's), one `ToAddress`, `CcAddress` or `BccAddress` row per address. The To row whose address is the `recipientId` record's gets `RelationId` = that record and `RelationObjectType` its object. Other rows have `RelationId` null. | pending |
| D52-13 | observed | Lead `recipientId` with any `relatedRecordId`, logged: `UNKNOWN_EXCEPTION`, "WhatId is not available with saveAsActivity for sending emails to Leads." A `relatedRecordId` that can't be a Task What (a Contact): `UNKNOWN_EXCEPTION`, "SaveAsActivity is not allowed with whatId that is not supported as a task whatId." A missing `relatedRecordId`: `INVALID_CROSS_REFERENCE_KEY`, "invalid cross reference id". | pending |
| D52-14 | observed | `sendRichBody: true`: `HtmlBody` is the body wrapped in `<html>…</html>` (plus a tracking image), `TextBody` and the Task description the body without tags. | pending |
| D52-15 | observed | Deleting the Task keeps the `EmailMessage` and sets its `ActivityId` to null. Deleting the `EmailMessage` deletes its Task. Deleting the recipient Contact keeps the `EmailMessage`, clears the relation's `RelationId`, and keeps the email Task with `WhoId` null (a plain Task on that Contact is deleted, D40-10). Deleting the `RelatedToId` Account deletes the `EmailMessage`. | pending |
| D52-16 | observed | REST create of `EmailMessage` works. Without `Status` it is "5" (Draft). Updating a non-draft fails: `INSUFFICIENT_ACCESS_OR_READONLY`, "Can only be updated in the draft state". | pending |
| D52-17 | observed | `/limits` has `SingleEmail` (trial: Max 15) and `MassEmail`. `Remaining` went to -2. Past the limit a send fails with `EMAIL_NOT_PROCESSED_DUE_TO_PRIOR_ERROR`, "Probably Limit Exceeded or 0 recipients". | pending |
| D52-18 | observed | `EmailMessage` describe: the fields in the table under "Catalog", `Status` picklist 0 New, 1 Read, 2 Replied, 3 Sent, 4 Forwarded, 5 Draft. `EmailMessageRelation`: `EmailMessageId` (required), `RelationId` (Contact\|Lead\|User), `RelationType` (ToAddress, CcAddress, BccAddress, FromAddress, OtherAddress), `RelationAddress`, `RelationObjectType` (read-only). | pending |

The `ToAddress` order for two addresses plus a `recipientId` put the recipient's address last. One sample isn't enough to tell the rule; the candidate keeps input order (gap G52-06).

## Known gaps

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

SalesCompel supplies the wording for these messages:

- Email templates: `Email templates aren't supported yet.`
- Email attachments: `Email attachments aren't supported yet.`
- Sender types other than CurrentUser: `Only the CurrentUser sender type is supported.`
- Threading tokens: `Email threading tokens aren't supported yet.`
- Missing Send Email permission: `You don't have permission to send email.`
- Sending turned off: `Email sending is not turned on for this SalesCompel deployment.`

## Locking

Pending. Plan 40's lock order gains `EmailMessage` before its Task. The table is written with the implementation.

## Acceptance

Pending. The JSforce and browser journeys run against a mail sink in CI.
