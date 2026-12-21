# Plan 80 — Email deliverability and list email: sources and decisions

Status: 2026-12-21, sources read and decisions recorded. Built so far: the
storage (Task 2), the access level gate for single email, flow email and
flow error email (Task 3: D80-01 to D80-05) and the ways to change the level
(D80-06: `org set` in Task 3, the endpoint in Task 4; no Setup page yet).
Bounces work (Tasks 5 to 8: D80-07 to D80-11, D80-13, D80-14): with the bounce
settings `serve` sends tracked mail with one-time return addresses, polls the
mailbox and marks emails, Contacts and Leads. The app doesn't warn yet.
This record is Task 1 of
[Plan 80](../superpowers/plans/2026-12-21-plan-80-email-deliverability.md);
the plan holds the full design, this record the sources, the marks and the
gaps. Plan 80 is a Short plan without a spec. Builds on
[Plan 79](plan-79-email-templates.md) (templates),
[Plan 52](plan-52-activity-email.md) (single email) and Plan 71 (outbox and
flow error emails).

Policy: [CLEAN_ROOM.md](../../CLEAN_ROOM.md). The maintainer has authorized
no Salesforce org for this plan, so nothing here is observed. No Salesforce
implementation, CLI, plugin or library source was read.

- `documented`: read in the official document named.
- `assumed (summary only)`: known only from a search-result summary of the
  official page named; the page itself was not read.
- `assumed`: a SalesCompel choice, or our own reading. Its reason is given.

## How the sources were read

All on 2026-12-21.

- **PDF guides (S13 to S18).** Downloaded from Salesforce's public
  documentation host, which serves them to anyone. Their text was extracted
  and searched for the subjects of this plan; the pages named below were read,
  not the whole guides. Page numbers are the ones printed on the page.
- **Help pages.** Read automatically they came without their text. In Task 3
  S1 to S5, S7, the first article of S6 and the page of the flow action (S19)
  were opened in a browser, and the parts on this plan's subjects were read.
  Before Task 9, on 2026-12-21, S9, S12, the first page of S10 and its article
  000390814 were read in a browser as well. Of the second page of S1, the
  second article of S6 and S10's article on limit types only search summaries
  are known.
- **`developer.salesforce.com` (S8, and the web versions of S11 and S13 to
  S18).** It refused automated reading (HTTP 403) and was not tried again.
- **`admin.salesforce.com`.** It refused as well (HTTP 403).
- **Release notes.** The Help pages gave no text, and no PDF was found.
- **RFCs and the IANA registry (R1 to R5).** Read directly. The last part of
  RFC 5321 (references and appendices) and of RFC 9989 (from section 9.1 on)
  was read through a page reader that condenses the text.

No third-party page is the basis of a decision.

## Sources

### Read

| Ref | Source | What it says, in our words | Mark |
|---|---|---|---|
| S1 | Help, [Guidelines for Configuring Deliverability Settings](https://help.salesforce.com/s/articleView?id=sales.emailadmin_deliverability.htm&language=en_US&type=5) | Three levels. No access stops all outbound mail; password resets still go out. System email only lets automatically generated mail out, with new-user and password mail as the examples. All email lets everything out and is the default of a new org that isn't a sandbox. The app's Send Email action needs all email. A hard bounce shows an alert beside the address, a soft one doesn't, and others can't mail the address until it is updated or confirmed. | documented |
| S2 | Help [000322724](https://help.salesforce.com/s/articleView?id=000322724&language=en_US&type=1), [000386989](https://help.salesforce.com/s/articleView?id=000386989&language=en_US&type=1) | The first names the level system email only as a common cause of `NO_MASS_MAIL_PERMISSION` for Apex mail. The second shows the same code around a workflow's email and puts it down to the single email permission; in the part read it doesn't name the level. | documented |
| S3 | Help [000386131](https://help.salesforce.com/s/articleView?id=000386131&language=en_US&type=1) | A level of no access or system email only is a reason for a missing Send Email button. | documented |
| S4 | Help [003037558](https://help.salesforce.com/s/articleView?id=003037558&language=en_US&type=1) | Apex exception mail goes out at every level, **no access included**, by design. Flow error mail isn't named in the part read. | documented |
| S5 | Help, [bounce handling](https://help.salesforce.com/s/articleView?id=sf.emailadmin_bounce_enable.htm&language=en_US&type=5) | Soft: a temporary failure, such as a full mailbox or a server that is down. Hard: a permanent one, such as an address that doesn't exist. 4xx codes stand for soft and 5xx for hard bounces; but providers follow no single standard, the reports are interpreted, and not every unreachable domain counts as hard. Both kinds set `EmailMessage.IsBounced`; only a hard one marks the contact or lead and fills its date and reason. The reason is the text of the bounce reply. The activity timeline shows bounces for all mail except list email and mail from cases. | documented |
| S6 | Help [000393553](https://help.salesforce.com/s/articleView?id=000393553&language=en_US&type=1) | The same two kinds. Hard: the domain doesn't exist or has no mail server, or the user name is wrong. | documented |
| S7 | Help [005232543](https://help.salesforce.com/s/articleView?id=005232543&language=en_US&type=1) | A bounced mark keeps users from mailing the record until they confirm the address and save. After a change of the address through the API the two fields have to be blanked. | documented |
| S19 | Help, [Send Email action](https://help.salesforce.com/s/articleView?id=platform.flow_ref_elements_actions_sendemail.htm&type=5) of flows | The level should be all email. At no access, a flow that sets neither a template nor logging runs on and sends nothing; with either, it returns an error. System email only isn't mentioned. | documented |
| S13 | [Object Reference for the Salesforce Platform](https://resources.docs.salesforce.com/latest/latest/en-us/sfdc/pdf/object_reference.pdf), version 68.0 (Winter '27), last updated 2026-11-06 | **Contact** (pages 1395 to 1398): `EmailBouncedDate` is a dateTime and `EmailBouncedReason` a string; both are nillable and can be set on create and update, and both are filled after a hard bounce when bounce management is on. Changing the fields by hand doesn't start bounce handling. `HasOptedOutOfEmail` is a boolean with a default, for create and update. `IsEmailBounced` is a read-only boolean, true after a soft or a hard bounce. **Lead** (pages 3235 to 3237): the same three fields, but the two bounce fields can only be updated, not set on create, and the text says "bounced" without naming a kind. No length is given for the reason. **EmailMessage** (page 2059): `IsBounced` is a boolean with a default, for create and update. It needs bounce management, and is set in orgs that use Lightning threading, not in those that use Ref ID threading. **ListEmail** (pages 3365 to 3376): recipients come from single recipients and from list views or campaigns; duplicate and invalid ones are dropped. Status values Draft, Scheduled, Running, Sent, Limit Error, Canceled. `TotalSent` counts bounced, opted-out and invalid addresses too. In its counters, a hard bounce is a domain that doesn't exist or an unknown recipient, a soft one a full mailbox or a server that is down for a while; these counters belong to Account Engagement. The body holds up to 32,000 characters, the subject 3,000. Single recipients are contacts, leads or campaign members (page 3377). `ListEmailSentResult` is new in API 67.0 (page 3379). | documented |
| S14 | [SOAP API Developer Guide](https://resources.docs.salesforce.com/latest/latest/en-us/sfdc/pdf/apex_api.pdf), version 68.0, last updated 2026-12-17 | `NO_MASS_MAIL_PERMISSION` means that the sender lacks the permission: Mass Email for mass mail, Send Email for single mail (page 53). The access level isn't mentioned. `EMAIL_ADDRESS_BOUNCED`: mail to a recipient has bounced (page 46). `MASS_MAIL_LIMIT_EXCEEDED`: the daily mass email limit is used up until the next day (page 52). `sendEmail` handles bounces for contacts and leads only, and only when the recipient is given by ID; otherwise they go to the sender (page 340). Single email ignores the opt-out by default, mass email always honours it and still goes to everyone else (page 341). Addresses in single email are checked for a wrong format and an earlier bounce (page 345). Mass email takes up to 250 IDs of one object (page 348). | documented |
| S15 | [REST API Developer Guide](https://resources.docs.salesforce.com/latest/latest/en-us/sfdc/pdf/api_rest.pdf), version 68.0, last updated 2026-10-09 | `/limits` has `MassEmail`, the daily number of mass emails to external addresses through Apex or the APIs, apart from `SingleEmail` (page 140). The example shows `Max` and `Remaining` 5000 for `MassEmail` (page 37). Whether list email sent in the app shows in that entry isn't said. | documented |
| S16 | [Apex Developer Guide](https://resources.docs.salesforce.com/latest/latest/en-us/sfdc/pdf/salesforce_apex_developer_guide.pdf), version 68.0, last updated 2026-10-23 | Mass and list email together reach at most 5,000 external addresses per licensed org and day, and the day is GMT. Developer Edition and trial orgs get 10. An address counts each time it is used. Recipients are contacts, person accounts, leads and the org's own users. No Visualforce templates in mass email (all page 361). Past the limit, mass email is refused with `MASS_MAIL_LIMIT_EXCEEDED` (page 488). | documented |
| S17 | [Metadata API Developer Guide](https://resources.docs.salesforce.com/latest/latest/en-us/sfdc/pdf/api_meta.pdf), version 68.0, last updated 2026-12-11 | `EmailAdministrationSettings` (pages 2155 to 2158): bounce handling is a setting per org, on by default. Sending the sender a copy of each bounce is off by default and needs bounce handling. List emails are logged as activities by default. Its field table has no access level. | documented |
| S18 | [Actions Developer Guide](https://resources.docs.salesforce.com/latest/latest/en-us/sfdc/pdf/api_action.pdf), version 68.0, last updated 2026-10-09 | With a template or with logging, `emailSimple` uses another API underneath and the single email limit (pages 107 and 109). Nothing on the access level or on bounced addresses. | documented |
| R1 | [RFC 3464](https://www.rfc-editor.org/rfc/rfc3464.txt) | The `multipart/report` delivery report goes to the return address; `Action` and `Status`; reports are easy to forge. | documented |
| R2 | [RFC 5321](https://www.rfc-editor.org/rfc/rfc5321.txt) | A local part has at most 64 octets. Reports have an empty return path. A lost reply after the final dot leads to duplicates (4.5.3.2.6, 6.1). Servers don't change the return path (Appendix C). | documented |
| R3 | [RFC 1939](https://www.rfc-editor.org/rfc/rfc1939.txt), [RFC 3834](https://www.rfc-editor.org/rfc/rfc3834.txt) | POP3 `UIDL`, `TOP`, the exclusive lock, deletion only at `QUIT`. Automatic replies go to the return path and carry `Auto-Submitted`. | documented |
| R4 | [RFC 3463](https://www.rfc-editor.org/rfc/rfc3463.txt), [RFC 7505](https://www.rfc-editor.org/rfc/rfc7505.txt), [IANA enhanced status codes](https://www.iana.org/assignments/smtp-enhanced-status-codes/smtp-enhanced-status-codes.xhtml) | What each status code blames: the recipient's address or mailbox, the sender, routing, or nothing in particular. | documented |
| R5 | [RFC 9989](https://www.rfc-editor.org/rfc/rfc9989.txt) (DMARC, replaces RFC 7489) | SPF helps DMARC only when the envelope sender's domain aligns with the From domain, strictly or by the same organizational domain (examples in Appendix B.1.1). One aligned pass, by SPF or DKIM, is enough. | documented |

### Known from search summaries only

Each row is `assumed (summary only)`.

| Ref | Page | What the summary says |
|---|---|---|
| S1 | Help, [sandbox deliverability](https://help.salesforce.com/s/articleView?id=sf.data_sandbox_email_deliverability.htm&language=en_US&type=5) | New sandboxes start at system email only. The first page of S1, which was read, says the same. |
| S6 | Help [000159839](https://help.salesforce.com/s/articleView?id=000159839&language=en_US&type=1) | Workflow alerts don't use bounce management. |
| S8 | Field reference, [Contact](https://developer.salesforce.com/docs/platform/field-reference/references/field-reference/salesforce-field-reference-contact.html), [Lead](https://developer.salesforce.com/docs/platform/field-reference/references/field-reference/salesforce-field-reference-lead.html) | `EmailBouncedReason` has a length of 255. (The types are in S13.) |
| S9 | Help, [list email considerations](https://help.salesforce.com/s/articleView?id=sales.email_list_email_considerations.htm&language=en_US&type=5) | Not sent to a person whose earlier email bounced, who has no address or who opted out. One record chosen twice gets one email; two records with the same address get one each. If the org enforces email privacy, people who declined processing or marketing, asked to be forgotten or have no Individual record are skipped too. The email's log keeps the template's merge fields, not the merged text. |
| S10 | Help, [list email limitations](https://help.salesforce.com/s/articleView?language=en_US&id=limitations_email_list_email.htm&type=0), [limit types](https://help.salesforce.com/s/articleView?id=000386730&language=en_US&type=1), [000390814](https://help.salesforce.com/s/articleView?id=000390814&language=en_US&type=1) | Up to 200 people can be chosen by hand in a list view. List and mass email share the daily limit, typically 5,000 recipients, 10 external ones in trial and developer orgs. A list email's body holds up to 32,000 characters and its subject 3,000. A list over the limit goes to nobody, and unsent mail isn't kept for the next day. The last article has the counter restart by the org's time zone, against S16. |
| S11 | [`ListEmail`](https://developer.salesforce.com/docs/platform/object-reference/references/standard-objects/object-listemail.html), web version | Replaced by S13. |
| S12 | Help, [enable list email](https://help.salesforce.com/s/articleView?id=email_list_email_enable.htm&language=en_US) | A separate system permission, Allow sending of List Emails, given through a permission set. |

## Release notes

The roadmap dates from 2026-11-04. Neither the Winter '27 release notes nor
their change log could be read as pages. Search summaries show:

- no change to the access levels, to bounce handling or to the list email
  limit, and no such entry in the change log for November and December 2026;
- a clarification that a Deliverability setting also controls the
  verification of new email addresses;
- a release update enforced on 2026-12-01: users with an unverified address
  can't send;
- a redesigned List Sends page in the small-business editions.

None of these changes a decision here (`assumed (summary only)`). S13 adds,
as `documented`, that API 67.0 brought `ListEmailSentResult` and new
`ListEmail` fields such as `CcAddress` and `ReplyToName`; both are part of
G80-11.

## Decisions

| ID | Decision | Mark | Source or reason |
|---|---|---|---|
| D80-01 | Three access levels per org: `none`, `system`, `all`. A missing or unknown level refuses every message. | levels documented; refusing on a missing level assumed | S1; fail closed |
| D80-02 | Existing and new tenants get `all`. | documented for the default of a new org; assumed for existing ones | S1; the upgrade changes nothing that is sent |
| D80-03 | Every message has a class. User mail (`emailSimple`, flow Send Email, list email) goes out only at `all`; system mail (flow error emails) at `system` and `all`. The level counts when a delivery is attempted: mail that waits while the level is lowered and raised again, with no attempt in between, is sent. | that `system` lets automatically generated mail out: documented; flow error emails as such mail, and stopping them at `none`: assumed | S1. **Differs from its nearest relative:** Apex exception mail goes out at `none` too (S4). S1 says that no access stops everything but password resets, and a test copy set to `none` must stay silent, so flow error mail stops there. The failure is in the flow run log all the same |
| D80-04 | One gate checks the level when a message is queued and again right before each delivery. A message refused at delivery fails for good. | assumed | Our design |
| D80-05 | The refusal is `NO_MASS_MAIL_PERMISSION` with our own text, for `emailSimple` and for flows, always as an error. Input errors come first; for `emailSimple` the level comes before the user's permission, for a flow after it. | the code for a missing permission, and for the level in Apex: documented; for `emailSimple` and flows, and the order: assumed | S14, S2. **Differs from S19:** at no access a flow without template and logging sends nothing and reports no error. We report it, so nobody takes unsent mail for sent. **Changed in Task 3:** the order for flows |
| D80-06 | Changed by a user with Modify All Data, or by the operator with `org set`. | assumed | Our design |
| D80-07 | Bounces arrive in a mailbox the server polls over POP3. | assumed; the protocol documented | R3; no hosted service, no open port |
| D80-08 | Tracked mail leaves from a one-time return address with a random token; only the token's hash is stored. | assumed; the limit of 64 octets and the alignment rule documented | R2, R5 |
| D80-09 | Tracked: mail with exactly one recipient that belongs to a logged email, or to a Contact or Lead with that address. List email is tracked, flow mail isn't. | contacts and leads only: documented; the rest assumed | S14. S5 says that the timeline shows no bounce for list email, S9 that an earlier bounce stops one; we track it |
| D80-10 | Only a delivery status report counts. Hard are `5.1.1`, `5.1.2`, `5.1.3`, `5.1.6`, `5.1.10` and `5.2.1`, and only for the address the mail went to, not for one its server forwarded it to; everything else is soft. | what the codes blame, and a full mailbox as soft: documented; the choice of hard codes assumed | R1, R4, S5, S6. S13 draws the same line for `ListEmail` counters. **Differs from S5,** which calls 5xx codes hard, though it also says that reports are interpreted: a hard mark stops mail to a person, so a fault that can be ours must not set it |
| D80-11 | Every bounce sets `IsBounced` on the logged email. A hard one also sets the date and the reason on the person, if the address is still the same. No automation runs. | the fields, hard only for the person, and soft setting `IsBounced`: documented; no automation assumed | S13, S5 |
| D80-12 | Changing Email through the API doesn't clear a bounce; the app's form and the "address is correct" button blank both fields. The dialog doesn't send to a bounced address until then. | that both fields can be updated and must be blanked through the API, and that a bounced address can't be mailed until it is updated or confirmed: documented; our form and dialog assumed | S13, S1, S7 |
| D80-13 | The mailbox is read oldest first within fixed budgets. At most 256 KiB of a message are read; a report counts when its status part lies complete within them. Only mail to a tokened address is deleted. | assumed | Our design |
| D80-14 | The operator's mailbox setting is the only switch. Without it nothing is tracked. | assumed; **differs** from the documented setting per org, on by default | S17; G80-21 |
| D80-15 | New fields on Contact and Lead: `HasOptedOutOfEmail`, `EmailBouncedDate`, `EmailBouncedReason` (255). The bounce fields can be set on create for Contact and **not for Lead**; everything else on create and update. `HasOptedOutOfEmail` is a checkbox and so has no field-level security here (G80-23); the bounce fields have it. Lead conversion keeps an opt-out. | types and flags documented; the length assumed (summary only); access, layout and conversion assumed | S13, S8. **Changed in Task 1:** the Lead flags. **Changed in Task 2:** access to the opt-out follows the object, not a field permission |
| D80-16 | An own endpoint for 1 to 200 Contacts or Leads; no `ListEmail` objects. | 200 documented; the endpoint assumed | S10. S14 allows 250 IDs in the SOAP call. Our statuses, assumed: 201 for a new list and for a repeat of the same request; email off 400 `UNKNOWN_EXCEPTION`; a level that blocks user mail 403 `NO_MASS_MAIL_PERMISSION` (single email reports the same code inside its action result); no Send Email 403 `INSUFFICIENT_ACCESS`. A list's ID has the key prefix `0XB`, assumed to be the reference product's for `ListEmail` and not checked against a source |
| D80-17 | Skipped: people the sender can't read, without a usable address, opted out, or with a bounced address. One record chosen twice gets one message; two people with one address get one each. | opt-out in mass email, and that a list email drops duplicate and invalid recipients: documented; opt-out and bounce in list email, and one address on two records: documented (S9, read 2026-12-21); hidden fields assumed | S14, S13, S9. S9's email privacy rules need the Individual object, which we don't have |
| D80-18 | `MassEmail`: 5,000 addresses per UTC day, apart from `SingleEmail`; the operator can set another number. A list that doesn't fit is refused as a whole with `MASS_MAIL_LIMIT_EXCEEDED`. | the number, the GMT day, counting each address, the `/limits` entry and the code documented; refusing the whole list documented (S10, 000390814); its HTTP status 400 assumed; that `/limits` counts list email, and the operator's setting, assumed | S15, S16, S14, S10. **Changed in Task 1:** the plan had single email's code. **Conflict:** one article of S10 uses the org's time zone; we follow S16. Trial and developer orgs get 10 (S16); our default is a licensed org's |
| D80-19 | At most one message per person. If it can't be known whether the server took the message, the person ends as `unknown` and isn't sent to again. A person found opted out, bounced or deleted at the handover is skipped, a bounce there always as `not-eligible`, because the sender's field access isn't known at that point. | assumed; the lost reply documented | R2 |
| D80-20 | A list is `Running`, then `Sent`. Each person has a status and a reason. Lists are kept for 90 days. | the two names documented; the rest assumed | S13. Our count of sent mail leaves skipped people out, while `TotalSent` includes them |
| D80-21 | Sending needs the Send Email permission. A list is visible to its sender and to users with View All Data or Modify All Data. | assumed; **differs** from the documented own permissions for mass email (S14) and list email (S12) | S14, S12; G80-12 |
| D80-22 | One message per person with one address, merged as the sender and logged. Classic text, HTML and custom templates only. | no Visualforce in mass email documented; the rest assumed | S16, Plan 79 |

### Decided on 2026-12-21

- `HasOptedOutOfEmail` is added to Contact and Lead, although the brief
  doesn't name it: list email can't honour an opt-out that can't be stored.
- Two existing tests change what they expect, and each keeps an exact
  assertion: `internal/platform/bulk_query_test.go` gets the opt-out column
  and its value back into the observed Contact query, and
  `internal/platform/http_limits_test.go` expects `MassEmail` 5,000 instead of
  the trial value 10.
- Where a page could not be read, Tasks 2, 3 and 9 of the plan may go on with
  the assumed value. The gap stays in this record.

## Gaps

| ID | Gap |
|---|---|
| G80-01 | Some Help pages (the second pages of S1 and S6; S10's article on limit types) and the field reference (S8) could not be read as pages, or not yet. What only they say stays assumed: the length of 255 and that workflow alerts don't use bounce management. |
| G80-02 | No sandbox type, so no automatic `system` level for a test copy. |
| G80-03 | What `emailSimple` answers through REST under a restricted level isn't documented in what was read, nor what a flow does at system email only. At no access a flow without template and logging is documented to send nothing without an error; ours always reports one (D80-05). |
| G80-04 | Whether flow error emails follow the level isn't documented in what was read. Apex exception mail ignores it (S4); ours stops at `none` (D80-03). |
| G80-05 | Bounces of messages with several recipients and of flow mail aren't tracked. |
| G80-06 | `emailSimple` doesn't refuse a bounced address and doesn't check `HasOptedOutOfEmail`. The SOAP call checks for a bounced address (`EMAIL_ADDRESS_BOUNCED`) and ignores the opt-out by default (S14); what `emailSimple` does isn't documented (S18). |
| G80-07 | Whether bounce marks run automation isn't documented in what was read; here they don't. |
| G80-08 | An address the relay refuses at once gives an error, not a bounce mark. |
| G80-09 | No `IsEmailBounced` field (S13: on Contact, true after soft and hard bounces), no copy of the bounce to the sender, no `EmailAdministrationSettings` metadata. |
| G80-10 | Closed in Task 1: both bounce fields can be set on create for Contact and not for Lead (S13, D80-15). |
| G80-11 | No `ListEmail`, `ListEmailRecipientSource`, `ListEmailIndividualRecipient` or `ListEmailSentResult` objects. |
| G80-12 | No separate permission for list email or mass email. |
| G80-13 | No whole list view or campaign as the source, no schedule, cancel, draft, attachments or subject edit. `ListEmail`'s length limits (S13: body 32,000, subject 3,000) aren't applied. |
| G80-14 | The log shows the merged text, where the reference product's list email log keeps the raw merge fields (S9). |
| G80-15 | An `EmailMessage` stays logged when its list delivery fails later, as for flow mail (G71-12). |
| G80-16 | Mailboxes that allow only OAuth sign-in can't be polled; no IMAP and no webhook. |
| G80-17 | No open or click tracking, unsubscribe page or campaign email: out of the brief's scope. |
| G80-18 | Nothing observed: no authorized org. |
| G80-19 | Converting an opted-out Lead into an existing Contact doesn't opt that Contact out. |
| G80-20 | A relay that rewrites the envelope sender loses the bounces unnoticed; one that accepts a single sender refuses all tracked mail. The server can't detect the first. |
| G80-21 | No bounce management setting per org (S17 has one, on by default); the operator's mailbox setting is for the whole server. |
| G80-22 | A permanent failure reported without a precise code (`5.0.0`, or no code) marks only the message, not the person. |
| G80-23 | Access to `HasOptedOutOfEmail` can't be limited by field. Checkboxes have no field-level security in SalesCompel (`metadata.Permissionable` covers only nillable fields), so whoever can read or edit the Contact or Lead can read or edit its opt-out. |
| G80-24 | `CampaignMember.HasOptedOutOfEmail` (Plan 41) stays false: the opt-out of the Contact or Lead isn't copied to it. |
| G80-25 | A data load can't set the bounce fields of a Lead when it creates the record, because they can only be updated (D80-15). |
| G80-26 | Mail to a Lead that is converted before the bounce arrives marks only the converted Lead, and a conversion doesn't carry a mark over. The new Contact is marked by the next mail that bounces. |

## Not checked

- Nothing was compared with a Salesforce org. Of the rows above, only
  D80-01 to D80-05 (without list email), D80-06 without its Setup page, and
  D80-08 and D80-09 without the operator's settings, and the storage of D80-15
  are built so far.
- The release notes themselves, and everything named in G80-01.
- The guides were searched for this plan's subjects and not read in full. That
  a guide is silent on something means only that the search found nothing.
