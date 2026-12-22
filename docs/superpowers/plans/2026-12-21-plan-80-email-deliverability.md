# Plan 80 — Email deliverability and list email: implementation plan

> **For agentic workers:** implement task by task; steps use checkbox (`- [ ]`) syntax for tracking. Each task ends in one signed-off commit.

**Goal:**
- **Access level.** Each org has one email access level: no access, system email only, or all email. One gate enforces it for every message, when it is queued and again when it is delivered.
- **Bounces.** Tracked mail leaves with a one-time return address. A non-delivery report to that address marks the logged `EmailMessage` and, for a permanent failure, the Contact or Lead. The app warns before mail goes to a bounced address.
- **List email.** A user sends one Classic template to up to 200 Contacts or Leads chosen in a list view. Each person gets an own message, merged as the sender and logged, within a daily limit. Retries never resend to someone who already got it.

**Architecture:**
- **`internal/mail/gate`** (new) wraps the transport. It alone calls a transport's `Send`. A caller asks it for a permit inside the tenant's transaction and delivers through the permit.
- **`internal/mail/bounce`** (new) holds the return-address token, the parser for delivery reports and the mailbox poller. **`internal/mail/pop3`** (new) is a small POP3 client on the standard library.
- **`internal/records`** gets one function that writes bounce marks through `updateRecord`, as lead conversion does (`lead.go:41`).
- **`internal/platform`** gets the settings endpoint, the list email endpoints and the worker that prepares list recipients. The existing outbox worker (`internal/mail/outbox/worker.go`) delivers them.
- **Web.** A Setup page for the access level, a bounce warning in the email dialog, and row selection with a list email dialog in list views.

**Tech Stack:** Go (`go.mod`), PostgreSQL 17, pgx v5, Vue 3 + TypeScript (`web/`), the Node acceptance client, the Python probe. No new dependency.

**Spec:** none. Plan 80 is a Short plan (roadmap §1, "Design depth"). ·
**Record:** `docs/compat/plan-80-email-deliverability.md` (Task 1) ·
**Brief:** [plan-80-email-deliverability.md](../../paths/plan-80-email-deliverability.md) ·
**Issue:** [#142](https://github.com/occupysaas/salescompel/issues/142) · **Builds on:** Plan 79 ([record](../../compat/plan-79-email-templates.md)), Plan 52 ([record](../../compat/plan-52-activity-email.md)), Plan 71 (outbox and flow error emails).

## Sources (no authorized org)

Nothing here is `observed`.

**How these were read.** On 2026-12-21 every `developer.salesforce.com` page tried refused automated reading (HTTP 403), and `help.salesforce.com` pages loaded without their text. So S1 to S12 come from search-result summaries of the named official pages. A decision that rests on them alone is marked **assumed (summary only)**; where a line cites only S1 to S12 and no mark, the same mark applies. S13 to S18 are the PDF guides Salesforce publishes. In Task 3 S1 to S5, S7, one article of S6 and the page of the flow action were read in a browser, and before Task 9 S9, S12 and two pages of S10; the record holds what they say and the marks that changed, and **it wins over the marks below**. Task 1 read the parts named in the [record](../../compat/plan-80-email-deliverability.md), and only facts found there are `documented`. The RFCs and the IANA registry were read as far as the record says.

**Where a page couldn't be read** (decided on 2026-12-21), Tasks 2, 3 and 9 go on with the assumed value, and the gap stays in the record.

| Ref | Source | What it settles |
|---|---|---|
| S1 | Help, [Guidelines for Configuring Deliverability Settings](https://help.salesforce.com/s/articleView?id=sales.emailadmin_deliverability.htm&language=en_US&type=5); [sandbox deliverability](https://help.salesforce.com/s/articleView?id=sf.data_sandbox_email_deliverability.htm&language=en_US&type=5) | Three levels. No access stops all outbound mail except password resets; system email only lets automatic mail such as new-user and password mail through; all email lets everything through. New non-sandbox orgs start at all email, sandboxes at system email only. |
| S2 | Help [000322724](https://help.salesforce.com/s/articleView?id=000322724&language=en_US&type=1), [000386989](https://help.salesforce.com/s/articleView?id=000386989&language=en_US&type=1) | `NO_MASS_MAIL_PERMISSION` for Apex mail and workflow actions refused by the level. |
| S3 | Help [000386131](https://help.salesforce.com/s/articleView?id=000386131&language=en_US&type=1) | A restricted level hides the Send Email button. |
| S4 | Help [003037558](https://help.salesforce.com/s/articleView?id=003037558&language=en_US&type=1) | Apex exception mail counts as a system notification and isn't stopped by the level. |
| S5 | Help, [bounce management](https://help.salesforce.com/s/articleView?id=sf.emailadmin_bounce_enable.htm&language=en_US&type=5) | Only hard bounces fill `EmailBouncedDate` and `EmailBouncedReason` and show an alert beside the address. Hard and soft bounces set `EmailMessage.IsBounced`. A full mailbox is a soft bounce. The reason is text from the bounce reply. |
| S6 | Help [000393553](https://help.salesforce.com/s/articleView?id=000393553&language=en_US&type=1), [000159839](https://help.salesforce.com/s/articleView?id=000159839&language=en_US&type=1) | Users can't email a bounced address until it is updated. Bounce information isn't shown for list and case email. Workflow alerts don't use bounce management. |
| S7 | Help [005232543](https://help.salesforce.com/s/articleView?id=005232543&language=en_US&type=1) | A user clears a bounce by confirming or changing the address and saving. A change through the API doesn't clear it; the two fields must be blanked. |
| S8 | [Contact field reference](https://developer.salesforce.com/docs/platform/field-reference/references/field-reference/salesforce-field-reference-contact.html), [`EmailMessage`](https://developer.salesforce.com/docs/platform/object-reference/references/standard-objects/object-emailmessage.html), [`EmailAdministrationSettings`](https://developer.salesforce.com/docs/atlas.en-us.api_meta.meta/api_meta/meta_emailadministrationsettings.htm) | `EmailBouncedDate` is a datetime, `EmailBouncedReason` a string of 255, `IsEmailBounced` a boolean. `IsBounced` needs bounce management. Bounce management is on by default in orgs since Summer '20. |
| S9 | Help, [list email considerations](https://help.salesforce.com/s/articleView?id=sales.email_list_email_considerations.htm&language=en_US&type=5) | Not sent to a person whose earlier email bounced, who has no address or who opted out. One record in several lists gets one email; two records with one address each get one. Shown in each person's activity timeline. |
| S10 | Help, [list email limitations](https://help.salesforce.com/s/articleView?language=en_US&id=limitations_email_list_email.htm&type=0), [limit types](https://help.salesforce.com/s/articleView?id=000386730&language=en_US&type=1), [000390814](https://help.salesforce.com/s/articleView?id=000390814&language=en_US&type=1); REST [limits](https://developer.salesforce.com/docs/platform/api-rest/guide/resources-limits.html) | List and mass email share a limit of 5,000 external addresses per GMT day, 10 in trial and developer orgs. Up to 200 people can be chosen by hand in a list view. Unsent mail isn't kept for the next day. `/limits` reports `MassEmail` apart from `SingleEmail`. |
| S11 | [`ListEmail`](https://developer.salesforce.com/docs/platform/object-reference/references/standard-objects/object-listemail.html) and its field reference | Status values Draft, Scheduled, Running, Sent, Limit Error, Canceled; `TotalSent`; the recipient objects. |
| S12 | Help, [enable list email](https://help.salesforce.com/s/articleView?id=email_list_email_enable.htm&language=en_US) | A separate permission for list email. |
| S13 | [Object Reference for the Salesforce Platform](https://resources.docs.salesforce.com/latest/latest/en-us/sfdc/pdf/object_reference.pdf), 68.0, 2026-11-06 | Types and flags of the person fields; `IsBounced`; `ListEmail`, its status values and its recipients. |
| S14 | [SOAP API Developer Guide](https://resources.docs.salesforce.com/latest/latest/en-us/sfdc/pdf/apex_api.pdf), 68.0, 2026-12-17 | `sendEmail`: status codes, opt-out, bounced addresses, what bounce management covers. |
| S15 | [REST API Developer Guide](https://resources.docs.salesforce.com/latest/latest/en-us/sfdc/pdf/api_rest.pdf), 68.0, 2026-10-09 | `MassEmail` and `SingleEmail` in `/limits`. |
| S16 | [Apex Developer Guide](https://resources.docs.salesforce.com/latest/latest/en-us/sfdc/pdf/salesforce_apex_developer_guide.pdf), 68.0, 2026-10-23 | The daily limit of mass and list email. |
| S17 | [Metadata API Developer Guide](https://resources.docs.salesforce.com/latest/latest/en-us/sfdc/pdf/api_meta.pdf), 68.0, 2026-12-11 | `EmailAdministrationSettings`: bounce handling is on by default. |
| S18 | [Actions Developer Guide](https://resources.docs.salesforce.com/latest/latest/en-us/sfdc/pdf/api_action.pdf), 68.0, 2026-10-09 | `emailSimple` uses another API with a template or a logged email. |
| R1 | [RFC 3464](https://www.rfc-editor.org/rfc/rfc3464.txt) | The `multipart/report` delivery report, sent in header and envelope to the return address; its `Action` and `Status`; reports are easy to forge. |
| R2 | [RFC 5321](https://www.rfc-editor.org/rfc/rfc5321.txt) | A local part has at most 64 octets and formally matters in case. Reports have an empty return path. A lost reply after the final dot leads to duplicates (4.5.3.2.6, 6.1). |
| R3 | [RFC 1939](https://www.rfc-editor.org/rfc/rfc1939.txt), [RFC 3834](https://www.rfc-editor.org/rfc/rfc3834.txt) | POP3 `UIDL`, `TOP`, the exclusive lock, deletion only at `QUIT`. Automatic replies go to the return path and carry `Auto-Submitted`. |
| R4 | [RFC 3463](https://www.rfc-editor.org/rfc/rfc3463.txt), [RFC 7505](https://www.rfc-editor.org/rfc/rfc7505.txt), [IANA enhanced status codes](https://www.iana.org/assignments/smtp-enhanced-status-codes/smtp-enhanced-status-codes.xhtml) | What each status code blames. The recipient's address or mailbox: X.1.1, X.1.2, X.1.3, X.1.6, X.1.10 (its domain takes no mail), X.2.1. The sender: X.1.7, X.1.8, X.7.20 to X.7.27. Routing: X.4.4. Nothing in particular: X.0.0, X.1.0. |
| R5 | [RFC 9989](https://www.rfc-editor.org/rfc/rfc9989.txt) (DMARC, replaces RFC 7489) | SPF helps DMARC only when the envelope sender's domain aligns with the From domain: the same organizational domain, or the same domain in strict mode. One aligned pass, by SPF or DKIM, is enough. |

## What the code does today

Every way out for mail, from reading the code:

| Path | Where | Today |
|---|---|---|
| `emailSimple`, also from the app's dialog | `internal/platform/email_send.go:49`, transport call `:131` | sends in the request |
| Flow Send Email action, from any flow or process | `internal/platform/flow_email.go:30` | queues in `sc_flow.email_outbox`, kind `action` |
| Flow error emails | `internal/flow/runlog/mail.go:50` (`Record`), `queueMail` below it | queues, kind `error` |
| Delivery of the queue | `internal/mail/outbox/worker.go`, transport call `:268` | leases, sends, retries after 1, 5, 15 and 40 minutes |

`email_send.go:131` and `worker.go:268` are the only two transport calls outside tests. Workflow email alerts are stored and not sent (G73-01), process email alerts are refused, and the product sends no password-reset or new-user mail.

- `mail.SMTP.Send` uses `SALESCOMPEL_SMTP_ENVELOPE_FROM` as the envelope sender when set, else the message's From (`internal/mail/smtp.go:81-90`).
- A lease that expires during a send is sent again (`worker.go`, `claim`). That is right for flow mail and wrong for list email (D80-19).
- `EmailMessage.IsBounced` exists and nothing sets it (`internal/metadata/seed_email.go:83`).
- Contact and Lead have **no** `HasOptedOutOfEmail`, `EmailBouncedDate` or `EmailBouncedReason`.
- `/limits` reports a fixed `MassEmail` of 10 (`internal/platform/limits_defaults.go:66`).
- List views have no row selection (`web/src/records/ObjectListView.vue`).

## Decisions made while planning

The record holds each as a D80 row with its mark.

### Access level

- **D80-01 Levels.** `none`, `system`, `all`. They are stored in `sc_flow.email_settings.access_level` with a CHECK and no column default. A missing row or any other value refuses every message. Levels assumed (summary only, S1); fail closed is our rule.
- **D80-02 Existing and new tenants.** The migration writes `all` for every existing tenant, which is what they do today, so the upgrade changes nothing that is sent. A new tenant gets `all`, the default of a non-sandbox org (assumed, summary only, S1). Both end up equal. There is no sandbox type here, so whoever restores a production copy for testing must lower the level (G80-02).
- **D80-03 Classes.** Every message has a class; the zero value is refused.

  | Class | Messages | `none` | `system` | `all` |
  |---|---|---|---|---|
  | user | `emailSimple`, flow Send Email action, list email | refused | refused | sent |
  | system | flow error emails | refused | sent | sent |

  Flow error emails as system mail is assumed from S4 (summary only). S1's password-reset exception has nothing to apply to, because no such mail exists.
- **D80-04 One gate, twice.** `gate.Authorize(ctx, tx, tenant, class)` reads the level in the caller's tenant transaction and returns a permit; `permit.Deliver` is the only road to the transport. Direct sends authorize before the allowance is taken and again in the send transaction. Queued mail is authorized when queued and again in a new transaction right before each delivery attempt.
  - The transaction that authorizes a queued message also stores `handed_at` on its outbox row, under the worker's own lease, and commits right before the handover. If the lease is lost, or the transaction fails, nothing is handed over. D80-19 uses this mark.
  - A queued message refused at delivery fails for good, with the category `blocked by the email access level`. It is never held back, so raising the level later doesn't release old mail.
  - A change takes effect for every message authorized after it commits. A message already handed to the transport can't be recalled.
- **D80-05 The refusal** is `NO_MASS_MAIL_PERMISSION` with the message "This organization's email access level doesn't allow this email." (our wording). S14 documents the code for a sender without the permission to send. Its use for the level is known for Apex and workflow only (assumed, summary only, S2), and is assumed for `emailSimple` and flows. A summary of the Help page on the flow action says that at no access, without a template or logging, the flow runs on and sends nothing, and that with either it returns an error. We always return the error, so nobody takes unsent mail for sent (G80-03). The order for `emailSimple`: input errors first, because `http_actions.go:55` parses each input before it calls `SendEmail`; then transport off, access level, user permission, template recipient, attachments, allowance. For a flow action: transport off, permission, input, as `QueueFlowEmail` checks today, then the access level (changed in Task 3: input errors come first here too, and an existing test holds that a refused input reads nothing). A flow action fails as it does when email is off. A flow error email refused at `none` gets the existing status `off`, whose text says that email is turned off.
- **D80-06 Who changes it.** A user with Modify All Data, in Setup, or the operator with `SALESCOMPEL_EMAIL_ACCESS=none|system|all salescompel org set`. An unset variable leaves the level alone.

### Bounces

- **D80-07 How bounces arrive: poll a mailbox over POP3** (decision 1).

  | Path | For | Against |
  |---|---|---|
  | **POP3 poll** (recommended) | No open port, no public endpoint, no provider. A few commands on `net/textproto`. The mailbox keeps the mail while the server is down. | One more credential. Minutes of delay. Needs a mailbox that accepts `name+tag` addresses. |
  | IMAP poll | Folders, partial fetch | A far larger protocol to write without a dependency |
  | Webhook | Fast | Formats differ per provider, so it needs a hosted service or a pipe on the mail server; a public endpoint and its own secret |
  | Own SMTP or LMTP listener | No mailbox | An MX record, port 25, TLS and spam become the operator's problem |
  | Pipe or Maildir | Simple | Works only with a mail server on the same host |

  The parser takes bytes, so another path can be added later.
- **D80-08 The return address.**
  - Operator settings: `SALESCOMPEL_BOUNCE_ADDRESS` (`bounces@example.com`), `SALESCOMPEL_BOUNCE_MAILBOX_URL` (`pop3s://user@host:995`, or `pop3://…` with STLS required; `?tls=none` for tests, as for SMTP) and `SALESCOMPEL_BOUNCE_MAILBOX_PASSWORD`. The address and the URL go together; one without the other, or a bad value, stops the start and names the variable, never the value.
  - Tracked mail leaves as `bounces+<org key><token>@example.com`. The org key is 12 hex digits, random per tenant: the brief's "bounce address per org". It selects the tenant and is not a secret (lookup: D80-11). The token is 128 random bits in 26 base32 characters.
  - The base name is at most 25 characters without `+`, because 25 + 1 + 12 + 26 = 64 octets (R2). It is compared without regard to case, since relays may change it.
  - The database holds only the token's SHA-256. The token is made right before the send, so the outbox never holds it, and it is never logged.
  - **`SALESCOMPEL_SMTP_ENVELOPE_FROM`** keeps its meaning for all untracked mail. The order is: the message's own return address, then that variable, then the From address. With no bounce mailbox set, everything stays as today.
  - The relay must accept any sender below that address and pass it on unchanged. One that accepts a single sender refuses all tracked mail; one that rewrites the envelope sender sends it, and the bounces never arrive (G80-20). The deployment page tells operators to send a test message to an address that doesn't exist and wait for the mark.
  - The envelope sender's domain is the one SPF checks. For SPF to count for DMARC it must align with the From domain (R5), so the bounce address should be in the senders' own organizational domain. Otherwise the relay must sign with an aligned DKIM key.
- **D80-09 What is tracked.** A message with exactly one envelope recipient that belongs to a logged `EmailMessage`, or to a Contact or Lead whose Email is that recipient. One token means one tenant, one address, and at most one message and one person. `emailSimple` with one address and list email are tracked. Several recipients, flow mail and flow error mail are not: with several recipients a token can't say who bounced, and S6 excludes alerts (G80-05). Bounce management covers contacts and leads only (documented, S14). S6 also says that bounce information isn't shown for list email, while S9 and the brief use it; we track it (decision 6).
- **D80-10 What counts as a bounce.** Only a `multipart/report` with `report-type=delivery-status` and exactly one tokened address in its outer `To`, `Delivered-To` or `X-Original-To` headers. The first recipient group with `Action: failed` counts. A group that names no `Final-Recipient` is soft: it doesn't say whose address failed (changed in Task 15). Everything else (delayed, delivered, relayed, expanded, an automatic reply, a malformed report) changes nothing, and is deleted if it came to a tokened address (D80-13).

  | Status | Kind |
  |---|---|
  | `5.1.1`, `5.1.2`, `5.1.3`, `5.1.6`, `5.1.10`, `5.2.1` | hard |
  | everything else: any `4.x.x`, any other `5.x.x`, a missing or malformed status | soft |

  The hard codes are those that R4 lays on the recipient's address or mailbox and that say it won't take mail. A hard bounce stops mail to a person, so a fault that can be ours must not cause one: `5.1.7` and `5.1.8` blame the sender's address, `5.7.x` the message or the sender's domain, `5.4.4` routing, `5.0.0` and `5.1.0` nothing in particular. `5.2.1` can also be temporary; then it comes as `4.2.1`, which is soft. S13 describes the same line for `ListEmail` counts: hard is a domain that doesn't exist or an unknown recipient, soft is a full mailbox or a server that is down for a while (documented). That it holds for person marks too is assumed (summary only, S5), and so is `5.2.2` as soft. One summary calls every 5xx code hard; we don't follow it, because a hard mark stops mail to a person; the choice of codes is ours, from R4. A server that reports an unknown user without a precise code gives only a soft bounce (G80-22).
- **D80-11 What a bounce writes.**
  - Hard and soft: `IsBounced` true on the logged message. The field is documented (S13); that a soft bounce sets it is assumed (summary only, S5).
  - Hard only: `EmailBouncedDate` (the processing time) and `EmailBouncedReason` on the person (hard only is documented for Contact, S13; S13 says just "bounced" for Lead), only when the person's Email still equals the address that was sent to, with the row locked.
  - The reason is the report's `Diagnostic-Code`, else its status: made valid UTF-8, control characters replaced, white space joined, cut to 255 characters. It is untrusted text and is shown as text only.
  - The writes use `updateRecord` with the system update stages, as `markConverted` does. Validation rules and automation don't run. No user made the change, and a flow that emails on update could otherwise mail a dead address in a loop (assumed, G80-07).
  - The token row is marked used in the same transaction. A second report for it does nothing.
  - **Finding the tenant.** `email_settings` has forced RLS, so a read by key outside a tenant's scope finds nothing, and the records login may read only `id` of `public.tenants` (`runtime_privileges.go:127-128`). The poller therefore lists the tenants as the outbox worker does (`worker.go:112`), reads each key in that tenant's own scope, and keeps key to tenant in memory for the round. The map is built at the first tokened address of a round and rebuilt at most once per round, when a key is missing, however many unknown keys arrive.
- **D80-12 Clearing and warning.** The API doesn't clear a bounce when Email changes (assumed, summary only, S7); both fields can be blanked. The app's record form blanks them when the user changes Email. The email dialog warns, shows the date and reason, and doesn't send while the record's bounced Email is among the recipients. The recipients are To, Cc, Bcc **and** the record's own Email that a template adds: the server adds it (`addTemplateRecipient`, `email_send.go:184`) and the dialog shows it as `fixedRecipient`. The user confirms the address, which blanks the fields, or takes it out; with a template that means removing the template. `emailSimple` itself doesn't refuse a bounced address (G80-06), although `sendEmail` has a code for it, `EMAIL_ADDRESS_BOUNCED` (documented, S14).
- **D80-13 Mailbox handling.** The mailbox must serve this purpose alone. One poll a minute, backing off to 15 minutes on failure.
  - **Order and budget.** **Oldest unseen first**, so newer junk can't push a report out of the round forever. The headers are read first (`TOP n 0`), at most 2,000 messages per round; only mail to a tokened address is read further, up to 256 KiB, at most 200 per round. Messages put aside have a budget of their own, 50 per round, longest due first. So 100,000 foreign messages take 50 rounds after a restart, not 500. Limits on line length, header size, parts (20) and nesting (3).
  - **What is deleted.** Only mail to a tokened address, and then on **every** final result: applied, nothing to do (used token, deleted record, changed address), not a failure (`delayed`, `delivered` and the like), not a report, or not parseable. A result that wrote something is final once its transaction committed. Otherwise such mail would stay the oldest unseen and hide every newer bounce.
  - **What is put aside.** A message that makes the code panic, at once, and one that fails in three rounds in a row. It is looked at again after 10 minutes, 1 hour, 6 hours and then daily, and is counted in the hourly log line. A database error keeps the message for the next round, until the third in a row; the round goes on with the next message.
  - **Unknown token.** A direct send commits its token only after the relay took the message (`email_send.go:131`), so a fast report can arrive first. A report with an unknown key or token is put aside, looked at once more 10 minutes after it was first seen, and then applied or deleted. A direct send ends its transaction within 10 seconds of the send (`emailCommitBound`), so 10 minutes is ample. Put aside, it doesn't use up the next rounds.
  - **Foreign mail** is never deleted. Its UIDs are remembered in memory and its number is logged at most once an hour, as a count only. At 100,000 messages in the mailbox the round stops and logs that it needs emptying. The deployment page says how: foreign mail can be deleted by hand at any time.
- **D80-14 The switch** is the operator's mailbox setting, for the whole server. There is no switch per org, because the brief doesn't ask for one (G80-21). Without the setting nothing is tracked, so the upgrade alone changes nothing.

### Person fields

- **D80-15 New fields** on Contact and Lead: `HasOptedOutOfEmail` (checkbox, false), `EmailBouncedDate` (datetime), `EmailBouncedReason` (string 255). Standard User may edit and Read Only may read the two bounce fields, as for `ParentId` in `0029_account_hierarchy.sql`. Changed in Task 2: `HasOptedOutOfEmail` gets no field permission, because checkboxes have no field-level security here (`metadata.Permissionable`, G80-23); it follows the object permission. A default layout nobody edited gains `HasOptedOutOfEmail`. Lead conversion copies the opt-out to a new Contact whatever the converting user may see or edit, because losing it would mail someone who opted out; an existing Contact keeps its own (G80-19). Changed in Task 1: the flags follow S13.

  | Field | Contact | Lead |
  |---|---|---|
  | `HasOptedOutOfEmail` | create, update | create, update |
  | `EmailBouncedDate`, `EmailBouncedReason` | create, update | **update only** |

  Creating a Lead with a bounce field is refused like any other field that can't be created. Types and flags are documented (S13). The length of 255 is assumed (summary only, S8). Access, layout and conversion are assumed.

### List email

- **D80-16 An own endpoint, no `ListEmail` objects** (decision 3). `POST candidate/listEmails` takes `{requestId, object, templateId, recipientIds}`: Contact or Lead, 1 to 200 IDs (S10). It answers 201 with the list's ID and counts. `GET candidate/listEmails` shows the newest 50, without paging, and `GET candidate/listEmails/{id}` shows one status per recipient.
- **D80-17 Who gets it.** Checked at `POST` and again before each person is queued:
  1. the sender can read the record: a missing, foreign or hidden ID gives `not-found`, all alike;
  2. the sender can read its Email and it is a usable address, else `no-address`;
  3. not opted out, else `opted-out`; no `EmailBouncedDate`, else `bounced`. That mass email always skips people who opted out is documented (S14), and so is that a list email drops duplicate and invalid recipients (S13). The opt-out for list email and the bounce rule are documented (S9, read before Task 9).

  Opt-out and bounce are read with system access, so a hidden bounce is still honoured (an opt-out can't be hidden, G80-23). If the sender can't read that field, the reason is `not-eligible`. The same ID twice counts once; two people with one address each get one (S9). Opt-out, bounce and deletion are read once more right before delivery.
- **D80-18 Limit** (decision 2). `MassEmail`: 5,000 addresses per UTC day, changed with `SALESCOMPEL_DAILY_MASS_EMAILS … org set`, counted apart from `SingleEmail`. The whole number of eligible people is charged in the transaction that stores the list. If it doesn't fit, nothing is stored and the answer is `MASS_MAIL_LIMIT_EXCEEDED`, the documented code for this limit (S14, S16). Changed in Task 1: the plan had single email's code. A person skipped later, before being queued, is refunded to the day that was charged. A queued message stays charged. The number, the GMT day, 10 for trial and developer orgs, one allowance for mass and list email, and counting an address each time are documented (S16); so is the `MassEmail` entry (S15). One Help article, known by summary only, has the day follow the org's time zone (S10); we follow S16.
- **D80-19 At most once.** The promise is never twice, and unknown when we can't tell:
  - `requestId` is unique per sender. The same request again returns the same list; the same ID with other content is refused.
  - Preparing a person is one transaction: lock the pending row, check, merge, log, insert the outbox row, set `queued`. A crash rolls all of it back. A failed preparation is tried again after 1, 5, 15 and 40 minutes (`due_at`), so one short outage fails nobody; the fifth failure is final.
  - A failure the server reported, or one before the end of the message was sent, is certain: it is retried after 1, 5, 15 and 40 minutes.
  - A failure after the final dot without a reply is uncertain (R2). For list email it ends as `unknown` and isn't retried.
  - **An expired lease** of a list message without `handed_at` was never handed over, so it goes back to be sent. Only one with `handed_at` ends as `unknown`. A certain failure clears the mark before the retry.
  - **The crash window** runs from the commit of `handed_at` to the commit of the result. A worker that dies in it leaves the person `unknown`, even if it died before the first byte left. They may or may not have the message; nobody gets it twice from us. Flow mail keeps today's behaviour, which may send twice.
- **D80-20 States.** List: `Running`, then `Sent` once nobody is pending or queued (two of the six documented values, S13). Recipient: `pending`, `queued`, `sent`, `failed`, `skipped`, `unknown`, with a reason. Lists are deleted 90 days after creation once nobody is pending or queued and no outbox row names them; after that the same `requestId` stores a new list (assumed; changed in Task 15).
- **D80-21 Access.** Sending needs the Send Email permission (`EmailSingle`), checked at `POST` and at each preparation; an inactive sender stops the rest. A list is visible to its sender and to users with View All Data or Modify All Data; anyone else gets 404. Recipient rows hold IDs, states and reasons, no addresses. A separate permission for mass email is documented (S14), one for list email is documented as well (S12, read before Task 9); both are a gap (G80-12).
- **D80-22 One message per person.** One address in To, no Cc or Bcc, merged as the sender by Plan 79's `mergeTemplate`, logged by Plan 52's `logEmail`. The log holds the merged text, not raw merge fields. Classic text, HTML and custom templates only.

## Decisions needed

All are settled for this plan. Numbers 4 and 5 were decided on 2026-12-21.

| # | Question | Answer or recommendation | State |
|---|---|---|---|
| 1 | How do bounces reach the server? | POP3 poll of a dedicated mailbox (D80-07). | Decided |
| 2 | Does list email count against `DailySingleEmails` or an own limit? | An own `MassEmail` limit of 5,000 (D80-18). `/limits` then reports 5,000 instead of the trial value 10. | Decided |
| 3 | `ListEmail` objects now? | Later (D80-16). The brief asks for sending and logging, and the objects bring scheduling, sharing and recipient sources. | Decided |
| 4 | Add `HasOptedOutOfEmail` to Contact and Lead, which the brief doesn't name? | Yes. List email can't honour an opt-out that can't be stored. | Decided on 2026-12-21 |
| 5 | Two existing tests change what they expect: `internal/platform/bulk_query_test.go:101-104` removes the opt-out column from the observed Contact query because it was missing, and `internal/platform/http_limits_test.go:65` expects `MassEmail` 10. | Yes, change both, and each keeps an exact assertion. The first then checks more of the observed query: the column and its exact value. The second expects exactly 5,000. | Decided on 2026-12-21 (Task 2, Task 9) |
| 6 | Track bounces of list email although one article says they aren't shown? | Yes, as the brief and S9 imply (D80-09). | Decided |
| 7 | Are flow error emails system mail, sent at `system` and stopped at `none`? | Yes (D80-03). | Decided |

No task needs a change to the CI workflow, the repository scripts or the file-size allowlist.

## Gaps (details in the record)

| # | Gap |
|---|---|
| G80-01 | The Help pages (S1 to S7, S9, S10, S12) and the field reference (S8) could not be read as pages. What only they say stays assumed. |
| G80-02 | No sandbox type, so no automatic `system` level for a test copy. |
| G80-03 | The exact refusal of `emailSimple` under a restricted level isn't documented in what was read. A summary says a flow's send may be dropped without an error; ours always fails (D80-05). |
| G80-04 | Whether flow error emails follow the level isn't documented in what was read. |
| G80-05 | Bounces of messages with several recipients and of flow mail aren't tracked. |
| G80-06 | `emailSimple` doesn't refuse a bounced address, though the SOAP call checks for one (S14), and doesn't check `HasOptedOutOfEmail`, which the SOAP call ignores by default too. |
| G80-07 | Whether bounce marks run automation isn't documented in what was read; here they don't. |
| G80-08 | An address the relay refuses at once gives an error, not a bounce mark. |
| G80-09 | No `IsEmailBounced` field, no copy of the bounce to the sender, no `EmailAdministrationSettings` metadata. |
| G80-10 | Closed in Task 1: both bounce fields can be set on create for Contact and not for Lead (S13, D80-15). |
| G80-11 | No `ListEmail`, `ListEmailRecipientSource` or `ListEmailIndividualRecipient` objects. |
| G80-12 | No separate list email permission. |
| G80-13 | No whole list view or campaign as the source, no schedule, cancel, draft, attachments or subject edit. |
| G80-14 | The log shows the merged text, where S9's product shows raw merge fields. |
| G80-15 | An `EmailMessage` stays logged when its list delivery fails later, as for flow mail (G71-12). |
| G80-16 | Mailboxes that allow only OAuth sign-in can't be polled; no IMAP and no webhook. |
| G80-17 | No open or click tracking, unsubscribe page or campaign email: out of the brief's scope. |
| G80-18 | Nothing observed: no authorized org. |
| G80-19 | Converting an opted-out Lead into an existing Contact doesn't opt that Contact out. |
| G80-20 | A relay that rewrites the envelope sender loses the bounces unnoticed; one that accepts a single sender refuses all tracked mail. The server can't detect the first. |
| G80-21 | No bounce management setting per org; the operator's mailbox setting is for the whole server. |
| G80-22 | A permanent failure reported without a precise code (`5.0.0`, or no code) marks only the message, not the person. |
| G80-23 | Access to `HasOptedOutOfEmail` can't be limited by field, because checkboxes have no field-level security here. |
| G80-24 | `CampaignMember.HasOptedOutOfEmail` stays false: the person's opt-out isn't copied to it. |
| G80-25 | A data load can't set a Lead's bounce fields on create. |
| G80-26 | Mail to a Lead that is converted before the bounce arrives marks only the converted Lead, and a conversion doesn't carry a mark over. The new Contact is marked by the next mail that bounces. |

## Storage

`internal/migration/migrations/00NN_email_deliverability.sql`. `NN` is a placeholder: use the next free number while working and renumber at merge (`CONTRIBUTING.md`, "Migration numbers"). RLS, owner and grants follow `0036_flow_calls.sql`. New tables go into `sc_flow`, where the runtime check (`internal/platform/runtime_privileges.go`) already demands forced RLS and the `tenant_isolation` policy, so no privilege rule is loosened.

| Table or column | Content |
|---|---|
| `sc_flow.email_settings` | `tenant_id` PK; `access_level text NOT NULL CHECK (access_level IN ('none','system','all'))`; `bounce_key text NOT NULL UNIQUE CHECK (bounce_key ~ '^[0-9a-f]{12}$')`. No defaults. |
| `sc_flow.email_bounce_tokens` | PK `(tenant_id, token_hash bytea)`, 32 octets; `person_id`, `email_message_id` (at least one set); `address`; `created_at`; `bounced_at`. Index on `created_at`. Deleted after 30 days. |
| `sc_flow.list_emails` | PK `(tenant_id, id)`; `created_by`; `request_id`; `request_hash`; `object`; `template_id`; `charged_day`; `created_at`; `UNIQUE (tenant_id, created_by, request_id)` |
| `sc_flow.list_email_recipients` | PK `(tenant_id, list_email_id, person_id)`; `status` with CHECK; `reason`; `attempts`; `due_at timestamptz NOT NULL`; `email_message_id`; `updated_at`; FK to the list with cascade; partial index on `(tenant_id, due_at)` where `status='pending'` |
| `sc_flow.email_outbox` | kind CHECK gains `list`; nullable `handed_at timestamptz`, `person_id`, `email_message_id`, `list_email_id`; CHECK that a `list` row has a person and a list |
| `sc_setup.email_usage` | `mass_used integer NOT NULL DEFAULT 0`. `used` keeps having no default (`activity_email_test.go` checks that). |
| `sc_catalog.settings` | `daily_mass_emails integer CHECK (daily_mass_emails > 0)`; NULL is 5,000 |
| `public.contacts`, `public.leads` and their `sc_bin` tables | `has_opted_out_of_email boolean NOT NULL DEFAULT false`, `email_bounced_date timestamptz`, `email_bounced_reason varchar(255)`. In `sc_bin` the first is nullable and has no default, as every bin column; rows already there get false. |

Record IDs stay in token and list rows after a record is deleted; they are looked up before use and a missing record is a no-op.

## Global Constraints

- Clean room (`CLEAN_ROOM.md`): public documentation only, described in our own words. No new claim is `observed`.
- **Every message passes the gate** (D80-04). **Nothing from a mailbox is trusted** (D80-10, D80-13).
- `EmailMessage`, Contact and Lead are written only through `internal/records`. Settings, token and list tables are written by their own functions in the tenant's transaction, with RLS in force.
- No log line, error, API answer or test output holds a password, a token, a tokened address, a recipient address or text from a report. Errors carry categories, as `mail.SendError` does.
- No source file over 500 lines (`sh scripts/check-file-size.sh`). Sizes on 2026-12-21:
  - Must not grow: `internal/platform/http.go` (494), `candidate-acceptance-run.ts` (500), `candidate-openapi-traffic.ts` (496), `candidate-openapi-inventory.ts` (497), `candidate-openapi-contract.test.ts` (495), `candidate-openapi.test.ts` (554, allowlisted). Routes go into `http_setup_routes.go` (22), inventory entries into `test/candidate-openapi-inventory-plan80.ts`.
  - Watch: `candidate-acceptance-contract.test.ts` (487), `candidate-openapi-operations.ts` (466), `candidate-acceptance-contract.ts` (457), `internal/migration/migrate.go` (452), `outbox/worker.go` (357), `email_send.go` (338). If a task would take a file past 480 lines, a move-only commit comes first.
- No test compares elapsed time to a limit (`AGENTS.md`, "Timing in tests"). Workers and the poller take their clock and interval as fields; tests call one round directly and move the clock. A wait uses a deadline of many seconds that only a hang reaches.
- New endpoints go into `api/candidate-openapi.yaml` with `x-source: docs/compat/plan-80-email-deliverability.md`. UI text goes into `locales/messages/{en_US,de,fr,iw,pt_BR}.json`. Web work follows `docs/ui-ux.md`.
- Database tests need `TEST_DATABASE_URL`, `TEST_RECORDS_URL` and `TEST_IDENTITY_URL` on a throwaway PostgreSQL 17. A test skipped for want of them did not pass.
- **Checks before every commit** ("the checks" below):
  - Go: `gofmt -l .` prints nothing, `go vet ./...`, the task's tests with `-count=1`, `sh scripts/check-file-size.sh`.
  - `web/`: `npm test`, `npm run build`. `compat/clients/node/`: `npm run typecheck`, `npm run format:check`, the task's tests.
  - After each commit `scripts/check-dco.sh upstream/main HEAD`; from Task 2 on also `scripts/check-migrations.sh upstream/main HEAD`.
  - Before the push `npm --prefix compat/clients/node run check`. Full acceptance and Playwright run in Actions.
- Tasks 2, 3, 5 to 11 get an independent review of the final diff before the commit: they touch the migration, permissions, records, untrusted input or the way out for mail.
- Every commit is made with `git commit -s`.

## Security analysis and Review Focus

A reviewer tries each attack and names the test that stops it.

1. **A message that skips the gate.** A later caller sends directly, or a queued message outlives a lowered level. `TestOnlyGateSends` (Task 3) parses all non-test Go files under `internal/` and `cmd/`: outside `internal/mail/gate` no selector `.Send` may exist, called or not, so a method value such as `f := sender.Send` or `mail.Sender.Send` is caught too, and `net/smtp` is imported only by `internal/mail`. `TestQueuedMailBlockedAtDelivery` lowers the level after queuing.
2. **An unknown level.** `TestGateFailsClosed`: no row, an unknown class, and a level fed to the pure decision function that isn't one of the three.
3. **A forged bounce.** Whoever has no token can't guess 128 bits. A recipient sees the return address of their own mail and can forge a bounce for it: this marks themselves and that message, nothing else. No bounce raises rights or shows data. `TestBounceUnknownToken`, `TestBounceMarksOnlyItsPerson`.
4. **Another tenant's records.** The org key picks the tenant, and the token is looked up with that tenant's RLS in force. A valid token of tenant A behind tenant B's key finds nothing: `TestBounceTokenOtherTenant`. Both run with the records login, as the server does. A flood of junk keys costs one rebuild of the key map per round: `TestBounceKeyMapRebuiltOnce`.
5. **A replayed report.** `bounced_at` is set once. After the user confirmed the address, the old report again must not mark it: `TestBounceReplayAfterClear`.
6. **A stale report.** Mail went to the old address, the person has a new one: only `IsBounced` is set. `TestBounceAddressChanged`.
7. **Hostile MIME.** Huge headers, 10,000 parts, deep nesting, no closing boundary, wrong encodings, several tokened addresses, NUL and escape characters in `Diagnostic-Code`. `TestParseLimits`, `FuzzParseReport`.
8. **A hostile or broken mailbox server.** Endless lines, a wrong `STAT`, no answer: bytes per session and per line are bounded, and every command has a deadline. No password is sent before TLS unless `tls=none`. `TestPOP3Bounds`, `TestPOP3NeedsTLS`.
9. **Lost mail.** A message without a tokened address, or one whose transaction failed, is never deleted: `TestPollKeepsForeignMail`, `TestPollKeepsOnDatabaseError`. A report that overtakes its token isn't lost: `TestPollReportBeforeToken`. A flooded mailbox, notices that aren't failures and messages that break the code delay reports and don't hide them: `TestPollLimits`, `TestPollNoticesDontWedge`, `TestPollPanicsDontWedge`.
10. **Secrets.** `TestBounceConfigErrorsHideValues`, and `TestBounceLogsHoldNoSecrets`, which captures the log of a full round.
11. **Reading through a list email.** Hidden, foreign and missing people look alike; a hidden bounce is honoured but not named: `TestListEmailHiddenRecipient`, `TestListEmailHiddenBounce`.
12. **Sending twice.** Double `POST`, two workers, an expired lease before and after the handover, a lost reply, a shutdown during a send: `TestListEmailSameRequest`, `TestListEmailTwoWorkers`, `TestListLeaseExpiredBeforeHandover`, `TestListLeaseExpiredIsUnknown`, `TestListUncertainIsUnknown`, `TestListShutdownIsNotResent`.
13. **Passing the limit.** Two lists together over the maximum: `TestMassEmailConcurrentReserve`.
14. **Leaking addresses.** `TestListEmailOneRecipientEach` checks each message's envelope and headers.
15. **Resource use.** 200 people per request, 5,000 per day, one person per worker turn with tenants in turn, and list mail claimed after all other due mail: `TestListMailWaitsForOtherMail`.

---

### Task 1: Record and OpenSpec change

**This task is a gate.** It settles the levels, the default, the refusal code, the field types and the limit before Tasks 2, 3 and 9 start. Where a page couldn't be read, the decision stays `assumed (summary only)` and the gap stays in the record; those tasks may go on with the assumed value (decided on 2026-12-21).

**Files:**
- Create: `docs/compat/plan-80-email-deliverability.md`
- Modify: `openspec/changes/plan-80-email-deliverability/*` where the reading changes a decision

- [x] **Step 1:** Read the sources and note URL, date and mark for each fact. S1 to S12 couldn't be read as pages; S13 to S18 were read instead. Looked for first: what `emailSimple` returns under a restricted level (G80-03), whether flow error emails follow the level (G80-04), create and update flags of the three person fields (G80-10), and the list email rule on bounces (S6 against S9). Read the rest of RFC 5321 and RFC 9989 as well. A page that can't be read stays a gap.
- [x] **Step 2:** Check the release notes since the roadmap's last review for deliverability, bounce and list email changes. The pages couldn't be read; what search summaries say is in the record.
- [x] **Step 3:** Write the record in the shape of the Plan 79 record: sources, D80-01…22 with marks (`documented` only for what was read on the page itself), G80-01…22. Where the reading contradicts this plan, change the decision here, in the record and in the specs, and say so.
- [x] **Step 4:** Check that every `D80-` and `G80-` number used in the plan, the change and the record exists in the record. Commit `docs(plan-80): record, decisions and OpenSpec change`.

### Task 2: Tables, person fields, the migration

**Files:**
- Create: `internal/migration/migrations/00NN_email_deliverability.sql`, `internal/migration/email_deliverability_test.go`, `internal/metadata/seed_person_email.go`, `internal/platform/person_email_fields_test.go`
- Modify: `internal/migration/migrate.go` (manifest entry), `internal/metadata/seed.go` (settings row, Contact fields), `internal/metadata/seed_lead.go`, `internal/layout/body.go:60-65` (Contact and Lead), `internal/platform/bulk_query_test.go:101-104` (decision 5), `compat/schemafixture/main.go` (new tables in `tenant-counts`), `api/candidate-openapi.yaml` (the closed Contact and Lead schemas), `internal/platform/roles_test.go` (the new tables), `internal/migration/leads_test.go` (grants of a later migration), `internal/metadata/seed_lead_test.go` (three more Lead fields), `internal/platform/oldest_upgrade_test.go` (the random bounce key), `internal/platform/testdata/describe-field-types.json` (three more Contact fields)

**Behaviour:** "Storage" above and D80-02, D80-14, D80-15.
- The upgrade loops over tenants as `0029_account_hierarchy.sql` does: it skips a tenant without a catalog for the field rows, but writes `email_settings` for **every** tenant, or such a tenant could never send.
- `bounce_key` is `left(replace(gen_random_uuid()::text,'-',''),12)`: those 12 digits are random in a version 4 UUID, and no extension is needed.
- `SeedTenant` writes the same settings row with `ON CONFLICT DO NOTHING`. OAuth app creation can insert a tenant before its catalog is seeded (`oauth_store.go:340`). The migration gives such a tenant a settings row, and creating its first user later runs `SeedTenant`, which would otherwise fail on the key. An existing level is kept.
- A tenant row inserted after the upgrade has no settings until `SeedTenant` runs, so it can't send; it has no users either.

- [x] **Step 1:** Failing tests:
  - `TestEmailDeliverabilityUpgrade`: a tenant from before the migration equals one seeded after it, for fields, permissions and layouts. Both have `all`, and different keys of 12 hex digits. An edited layout is unchanged.
  - `TestPersonEmailFieldFlags`: describe gives the types and the create and update flags of D80-15's table. A Contact can be created with both bounce fields; a Lead with either is refused, and an update of them works.
  - `TestEmailSettingsProvisionAfterUpgrade`: a tenant without a catalog is upgraded, its level set to `none`, then `SeedTenant` runs: no error, one settings row, still `none` and the same key.
  - `TestEmailSettingsNoDefault`: an insert without `access_level` fails with `23502`, `'open'` with `23514`.
  - `TestEmailDeliverabilityIsolation`: for each of the four new tables tenant B reads 0 rows of tenant A, and an insert for A in B's scope fails with `42501`.
  - `TestPersonEmailBinColumns`: live and `sc_bin` columns agree, and a record binned before the upgrade gets an opt-out of false. That delete and undelete keep an opt-out and a bounce is in `TestPersonEmailFieldFlags`.
  - `bulk_query_test.go`: only `ReportsTo.Email` is still removed from the observed header, and the row has `"false"` for `HasOptedOutOfEmail` in the observed column's place.
- [x] **Step 2:** Run `go test -p 2 ./internal/migration ./internal/platform -run 'EmailDeliverability|EmailSettings|PersonEmail|TestQuery' -count=1`. Expected: FAIL, the relation doesn't exist.
- [x] **Step 3:** Implement.
- [x] **Step 4:** Run the whole packages `internal/migration`, `internal/metadata`, `internal/layout`, `internal/records` and `internal/platform`. Any other changed expectation about Contact or Lead fields is listed in the commit message with its reason.
- [x] **Step 5:** The checks. Commit `migration: email settings, bounce tokens, list email and person email fields`.

### Task 3: The access level gate

**Files:**
- Create: `internal/mail/gate/gate.go`, `gate_test.go`, `callers_test.go`; `internal/platform/email_level_test.go`, `internal/mail/outbox/worker_access_test.go`, `cmd/salescompel/admin_email_test.go`
- Modify: `internal/platform/email_send.go`, `flow_email.go`, `internal/flow/runlog/mail.go`, `internal/mail/outbox/worker.go`, `internal/metadata/org.go`, `cmd/salescompel/admin.go`; the fixtures that insert tenants by hand (`outbox/worker_test.go:91`, `runlog/mail_test.go:37`)

**Behaviour:** D80-01, D80-03 to D80-06.

```go
type Class int // the zero value is refused
const ( User Class = iota + 1; System )

var ErrBlocked = errors.New("blocked by the email access level")

func New(s mail.Sender) *Gate
func (g *Gate) Enabled() bool
// Check reads the level in tx, which must be scoped to tenant.
func Check(ctx context.Context, tx pgx.Tx, tenant string, c Class) error
func (g *Gate) Authorize(ctx context.Context, tx pgx.Tx, tenant string, c Class) (*Permit, error)
func (p *Permit) Deliver(ctx context.Context, m mail.Message) error
```

- A permit is good for one delivery; a second `Deliver` fails.
- `SendEmail` keeps its signature and wraps the sender. It checks once before the allowance is taken, so a refusal costs nothing, and authorizes again in the send transaction, just before the send.
- The outbox worker maps the kind to a class: `action` and `list` are user, `error` is system, anything else is refused. It authorizes in its own short transaction before each send, and holds no transaction during the send.
- A blocked row fails for good through the existing path, so a flow action's failure reaches the run log. A database error while reading the level is not a refusal: the row keeps its lease and is tried again.
- In that transaction the worker also sets `handed_at`, with the lease owner in the `WHERE`. No row updated means the lease is lost: nothing is sent. Every kind gets the mark; `claim` clears it when it takes a row again, and only Task 11 acts on it.
- **Flow error mail keeps its sender.** `errorMail()` reads the envelope address by asserting `EnvelopeFrom()` on `s.mailer` (`flow_error_email.go:12`), and a wrapped sender would lose it without an error. So `SetMailer`, `s.mailer` and `Options.Mailer` keep holding the raw transport, and the gate is built where a message is sent, in `SendEmail` and in the outbox worker. `queueMail` calls `gate.Check` only.
- Hand-made test tenants get a settings row in the fixture. The gate is never loosened for them.

- [x] **Step 1:** Failing tests:
  - `TestGateDecision`: the six cells of D80-03's table; the zero class, class 3, and the levels `""`, `"ALL"` and `"open"` are refused.
  - `TestGateFailsClosed`: no settings row gives `ErrBlocked`; a closed transaction gives an error that isn't `ErrBlocked`.
  - `TestOnlyGateSends` (Review Focus 1), with self-tests that `x.Send(ctx, m)`, `f := x.Send` and `mail.Sender.Send` are each reported, and a method declaration named `Send` is not. Today the repository has exactly the two uses named above.
  - `TestEmailSimpleBlocked`: at `none` and `system` the result is `NO_MASS_MAIL_PERMISSION`, the sink has 0 messages, `used` is unchanged, and there is no EmailMessage or Task.
  - `TestFlowEmailBlocked`: the action fails with that code and nothing is queued.
  - `TestFlowErrorEmailLevels`: at `system` queued and delivered; at `none` status `off` and no row.
  - `TestQueuedMailBlockedAtDelivery`: queued at `all`, lowered to `system`, one round: row `failed`, 0 messages, one run log entry with source `email-delivery`. Raised to `all` again and the clock moved by a day: still 0 messages.
  - `TestLevelReadErrorKeepsMail`: the authorizing transaction fails once: 0 messages, the row is still leased with `handed_at` null and not `failed`; after the lease expired on the test clock it is sent once.
  - `TestHandedAt`: the sink's callback reads the row during a send and finds `handed_at` committed; a worker whose lease was taken over sends nothing.
  - `TestFlowErrorEmailSender`: with `SALESCOMPEL_SMTP_ENVELOPE_FROM` the queued and the delivered From are that address, without it the deployer's, as before this task.
  - `TestEmailSimpleBlocked` also sends an invalid address at `none`: the input error comes back, not the level's.
  - `org set`: `SALESCOMPEL_EMAIL_ACCESS=system` stores it, an unset variable leaves it, `open` fails and names the variable.
- [x] **Step 2:** Run `go test -p 2 ./internal/mail/... ./internal/flow/runlog ./internal/platform ./cmd/salescompel -run 'Gate|Blocked|Level|HandedAt|ErrorEmailSender|OrgSet' -count=1`. Expected: FAIL.
- [x] **Step 3:** Implement.
- [x] **Step 4:** The same command passes, and so do these packages without `-run`. Existing send tests pass with their assertions unchanged.
- [x] **Step 5:** The checks. Commit `mail: enforce the org's email access level on every send`.

### Task 4: Deliverability settings endpoint

**Files:**
- Create: `internal/platform/http_email_deliverability.go`, `http_email_deliverability_test.go`; `compat/clients/node/test/candidate-openapi-inventory-plan80.ts`
- Modify: `internal/platform/http_setup_routes.go`, `http_email_settings.go`, `api/candidate-openapi.yaml`, the Node client's operation list and x-source check (`candidate-openapi-operations.ts`, `candidate-openapi-shell.ts`)

**Behaviour:**
- `GET` and `PUT candidate/emailDeliverability`, Modify All Data only, as `serveFlowErrorEmail` does. The body is `{accessLevel}`; `GET` adds `bounceMailbox`, a boolean saying whether the operator set one up, never its address. `PUT` refuses a missing or unknown field and an unknown value with 400.
- `candidate/email/settings` keeps its shape. `sendEmail` is true only when the user has the permission **and** the level is `all`, so today's app hides Send Email (S3).

- [x] **Step 1:** Failing tests: a round trip; 403 for a standard user on both methods; 400 for `"open"`, a missing field and an extra field, each leaving the row unchanged; 405 for `POST`; another tenant's level unchanged; `sendEmail` false at `none` and `system`, true at `all`.
- [x] **Step 2:** Run `go test -p 2 ./internal/platform ./api -run 'Deliverability|EmailSettings|OpenAPI' -count=1`. Expected: FAIL (404).
- [x] **Step 3:** Implement, with the contract entry.
- [x] **Step 4:** Tests pass, also `node --import tsx --test test/candidate-openapi*.test.ts`. The checks. Commit `platform: read and set the email access level`.

### Task 5: Return addresses and certain failures

**Files:**
- Create: `internal/mail/bounce/address.go`, `address_test.go`; `internal/mail/bounce/tokens.go`, `tokens_test.go`; `internal/platform/email_bounce.go`, `email_bounce_test.go`
- Modify: `internal/mail/message.go` (`EnvelopeFrom string` with `json:"-"`), `smtp.go`, `errors.go`, `config.go`; `internal/platform/email_send.go`, `email_log.go`, `flow_email.go`; `cmd/salescompel/serve.go`, `bulk.go`

**Behaviour:** D80-08, D80-09, and "certain" of D80-19.
- `ParseBase(address)`, `Base.Tag(orgKey, token)` and `Base.Parse(address) (orgKey, token, ok)`.
- `Mint(ctx, tx, tenant, target) (envelopeFrom string, err error)` returns `""` when no base is set or the target isn't trackable. The message then goes out as today.
- `logEmail` returns only an error today (`email_log.go:24`), but the token needs the message's ID. It returns the `EmailMessage` ID as well; its other caller, `flow_email.go:106`, ignores it.
- A direct send mints in its send transaction. If that rolls back after the mail left, the token is gone and a bounce is ignored. Until it commits, a report finds no token (D80-13, "Unknown token").
- The person is named only when the sender can read the Contact's or Lead's Email, as for the logged relation.
- `SendError` gains `Uncertain() bool`: true only when ending the message failed without a 4xx or 5xx reply from the server. `mail.Uncertain(err)` is also true for an error that isn't a `SendError`, such as a panic.
- Task 8 opens the mailbox. Until then `serve` refuses the bounce variables as not supported yet, so no tracked mail leaves without a reader.

- [x] **Step 1:** Failing tests:
  - `TestTagLength`: a 25-character base gives a local part of exactly 64 octets; 26 characters and a base with `+` are refused.
  - `TestTagRoundTrip`, also after upper-casing the whole address; a changed length, alphabet or domain isn't a tag.
  - `TestEnvelopePrecedence` with the sink's `MAIL FROM`: message address, then the variable, then From.
  - `TestMintStoresOnlyHash`: the row holds SHA-256 of the token, and no column holds the token.
  - `TestMintTargets`: one recipient with a logged message gives a token; two recipients, an unlogged message to no person, no bounce address set, and a person whose Email differs (then without the person) are as in D80-09.
  - `TestLogEmailReturnsID`: the returned ID is the logged row's, and the token row holds it.
  - `TestMessageJSONHasNoEnvelope`: the JSON of a message with the field set doesn't contain it.
  - `TestSendUncertain`: the sink closes after the dot without a reply: true. `451` after the dot, `550` for the recipient, and a close while a large message is still being sent: false. (A short message fits into the connection's buffer, so its end is sent before a close is noticed; that is uncertain.)
- [x] **Step 2:** Run `go test -p 2 ./internal/mail/... ./internal/platform -run 'Tag|Envelope|Mint|LogEmail|Uncertain|MessageJSON' -count=1`. Expected: FAIL.
- [x] **Step 3:** Implement. **Step 4:** Tests pass; the checks. Commit `mail: one-time return addresses and uncertain failures`.

### Task 6: Read delivery reports

**Files:**
- Create: `internal/mail/bounce/report.go`, `report_test.go`, `report_fuzz_test.go`, `testdata/*.eml` (written by us, `example.com` addresses)

**Behaviour:** D80-10 and D80-11's reason text. `ParseReport(r io.Reader, base Base) (Report, error)` is pure: no database, no network, no log. `Report` has `OrgKey`, `Token`, `Kind` (`None`, `Soft`, `Hard`) and `Reason`. It never reads the returned original message.
- Changed while building: at most 256 KiB are read and the rest is ignored, because a report may return the whole original with its attachments. A report whose status part lies complete within them counts; any other cut marks nothing. Parts behind the status part are not read, so the limit of 20 holds for those up to it. Only the report's own parts are looked at, so a status part nested at any depth is none.
- Also changed: the type `message/global-delivery-status` counts as well (RFC 6533). A relay may use it for SMTPUTF8 mail, which Go's client asks for whenever the relay offers it. `Report` also has `Recipient`, the address that failed: a server may forward our mail to another address that is dead, and that must not give a hard mark to the person (Task 7).

- [x] **Step 1:** Failing tests, a table over files:

  | Input | Kind |
  |---|---|
  | failed, `5.1.1`; `5.1.2`; `5.1.3`; `5.1.6`; `5.1.10`; `5.2.1` | hard, each |
  | failed, sender's fault: `5.1.7`; `5.1.8`; `5.7.1`; `5.7.23`; `5.7.26`; `5.7.27` | soft, each |
  | failed, unclear or routing: `5.0.0`; `5.1.0`; `5.1.4`; `5.4.4`; `5.4.6` | soft, each |
  | failed, `5.2.2`; `4.2.1`; `4.1.1`; `4.4.7`; no status; `banana`; `5.1.1.1`; `5.1.11` | soft, each |
  | `delayed`, `delivered`, `relayed`, `expanded` | none |
  | automatic reply with `Auto-Submitted`; plain text saying "550 user unknown" | none |
  | a token only in the returned message or the body | none, no token |
  | two different tokened addresses in `To` | none, no token |

  - `TestReason`: `smtp; 550 5.1.1 no such user` gives `550 5.1.1 no such user`; NUL, escape and newline become single spaces; invalid UTF-8 is replaced; 300 characters are cut to 255 characters, not octets.
  - `TestParseLimits`: over 256 KiB, over 20 parts, nesting over 3, a header block over 64 KiB, and a missing closing boundary end with an error or `None`, never with a panic.
  - `FuzzParseReport` with the files as seeds: no panic, reason at most 255 characters and valid UTF-8.
- [x] **Step 2:** Run `go test ./internal/mail/bounce -count=1`. Expected: FAIL. **Step 3:** Implement.
- [x] **Step 4:** Tests pass; run `go test ./internal/mail/bounce -run '^$' -fuzz FuzzParseReport -fuzztime 60s` once and note the result. The checks. Commit `mail: parse delivery status reports`.

### Task 7: Write bounce marks

**Files:**
- Create: `internal/records/email_bounce.go`, `email_bounce_test.go`
- Modify: `internal/platform/email_bounce.go`, `email_bounce_test.go` (from Task 5), `internal/records/lead_convert.go`

**Behaviour:** D80-11 and the conversion of D80-15.
- `records.MarkBounced(ctx, tx, mark)` runs as the tenant's default owner with system access and uses `updateRecord(…, maskSystemUpdate, …)` with the columns as extra values, as `markConverted` does. That mask has no hook, automation or trigger stage (`pipeline.go:103`, `slots.go:63`), but it keeps `StageValidate`, so the context also carries `systemWriteKey`, which skips validation rules (`validation_rules.go:16`). So the rule that a sent message is read-only (`email_message.go`) stays as it is for every other caller.
- `platform.ApplyBounce(ctx, keys, report, now)` finds the tenant in the round's key map (D80-11, "Finding the tenant"), opens its transaction, locks the unused token row, marks message and person, and sets `bounced_at`. The result is `applied`, `nothing to do` (deleted record, changed address, used token) or `unknown` (key or token); an error means try again.
- Changed while building: `records.MarkBounced` is a method of `Tx`. It locks the message's RelatedTo record, then the person, then the message, as the deletes of those records do. `bounce.Redeem` locks and uses the token. All tests are in `internal/platform/bounce_apply_test.go`, because they need a sent message.
- Also changed: a hard failure of another recipient than the address the mail went to is soft (`Report.Recipient`, Task 6).
- `EmailBouncedReason` is searchable like every other text field: it is one short, cleaned line, and search applies the field's permissions.
- Conversion: `conversionFields` drops what the user can't edit and `Tx.Read` what they can't see (`lead_mapping.go`, `lead_convert.go:98-100`), and the Contact hook empties extra columns on a create (`pipeline_save.go:94`). So the opt-out doesn't go through the mapping. `convertLead` reads it from the locked Lead row and, when true, writes it on the new Contact with `updateRecord(…, maskSystemUpdate, …)` in the same transaction.

- [x] **Step 1:** Failing tests:
  - Hard: `IsBounced` true; date equals the given clock; reason as parsed; `LastModifiedById` is the default owner. Soft: only `IsBounced`.
  - `TestBounceMarksOnlyItsPerson`: a second Contact with the same address is unchanged.
  - `TestBounceTokenOtherTenant`, `TestBounceUnknownToken`: no row changes in either tenant. These and all other tests of `ApplyBounce` use the records login (`TEST_RECORDS_URL`), not the owner, or RLS isn't tested.
  - `TestBounceKeyMapRebuiltOnce`: 50 reports with 50 junk keys in one round: the map is built once and rebuilt once. A tenant created after the build is found through the rebuild.
  - `TestBounceAddressChanged`: `IsBounced` only. An address that differs only in case still counts.
  - `TestBounceReplayAfterClear`: the second report leaves both person fields null.
  - `TestBounceDeletedRecords`: a deleted Contact or message gives no error, and the other one is still marked.
  - `TestBounceRunsNoAutomation`: an active validation rule that always fails doesn't stop the mark, and an after-save flow on Contact doesn't run.
  - `TestSentEmailStaysReadOnly`: a REST update of `IsBounced` is still refused.
  - Conversion: an opted-out Lead gives an opted-out new Contact, also when the converting user can't edit Contacts and a Contact rule refuses every save; an existing Contact's value doesn't change in either direction.
- [x] **Step 2:** Run `go test -p 2 ./internal/records ./internal/platform -run 'Bounce|SentEmail|Convert' -count=1`. Expected: FAIL. **Step 3:** Implement.
- [x] **Step 4:** Tests pass; the checks. Commit `records: mark bounced messages, contacts and leads`.

### Task 8: Poll the bounce mailbox

**Files:**
- Create: `internal/mail/pop3/pop3.go`, `pop3_test.go`, `pop3test/server.go` (in-process); `internal/mail/bounce/poller.go`, `poller_test.go`; `internal/platform/bounce_worker.go`, `bounce_worker_test.go`
- Modify: `internal/mail/config.go`, `cmd/salescompel/serve.go` (start the poller; the pool channel's size of 3 at `:198` grows with it)

**Behaviour:** D80-08's settings and D80-13.
- Commands: `USER`, `PASS`, `STLS`, `STAT`, `UIDL`, `TOP`, `RETR`, `DELE`, `QUIT`.
- One process polls at a time through a database advisory lock; the others skip the round. A mailbox locked by someone else is a skipped round, not an error.
- UIDs of foreign mail and of messages put aside are remembered in memory, with the time first seen, the failures and the next look, and forgotten when the mailbox no longer lists them. After a restart they are read again, foreign mail headers only. The three budgets are fields. A server without `TOP` gets `RETR`, cut at 256 KiB, which counts as a full read.
- A tokened message is deleted on every final result of D80-13, and when its token is still unknown at the second look. Expired tokens are deleted hourly.
- The poller starts only with bounce settings **and** SMTP on; settings without SMTP stop the start with a clear message. A panic in one message is caught and logged by type; that message is put aside, and the round goes on.

- Changed while building: the settings are read in `internal/mail/bounce/config.go`, which knows both the address and the mailbox. No `LIST` and no `CAPA`: `STLS` is sent and must be accepted before `USER`, and a refused `TOP` means a server without it. A message is read with `TOP n 4000`, so its end doesn't have to be read. `STAT` and `UIDL` must agree.
- A message whose reading ends the session counts as failed as well, so it blocks three rounds at most. A database error is logged by its SQLSTATE only.
- Also changed: a settled message is remembered until the mailbox stops listing it, because only `QUIT` deletes. A later round checks its header and repeats `DELE`, 200 per round, after all other work. A round takes no more messages once half of its 15 minutes or of its 256 MiB is used, so it reaches `QUIT`. The header is checked in every session before anything is deleted, and another return address under a known UID is a new message, because a server may reuse the UID of a deleted one. Storing a report may take a minute; then it counts as failed.
- Only CRLF ends a line. A bare LF and a dot inside a message must not end it, or its text would answer the next commands.
- `bulk` ignores the bounce settings: it sends no tracked mail.

- [x] **Step 1:** Failing tests:
  - `TestPOP3NeedsTLS`: without `STLS` on offer no `USER` is sent. `TestPOP3Bounds`: an endless line, a `STAT` that lies and a server that stops answering give an error (deadline injected).
  - `TestPollAppliesAndDeletes`: a sent message, a report built from the sink's `MAIL FROM`, one round: the Contact is marked and the mailbox is empty.
  - `TestPollKeepsForeignMail`: 2 rounds, the message is still there and was fetched once.
  - `TestPollKeepsOnDatabaseError`: the message stays, and the next round applies it. A message that fails in three rounds is put aside: not read at 9 minutes, read at 10.
  - `TestPollNoticesDontWedge`: 200 `delayed` notices to tokened addresses, then one good report: the first round deletes the 200, the second applies the report, and the mailbox is empty. The same with 200 reports whose token is used, and with 200 that can't be parsed.
  - `TestPollPanicsDontWedge`: 200 messages that panic (injected), then one good report: the second round applies it. The 200 are still there, and are read again at 10 minutes, 50 per round, while a new report in the same round is applied.
  - `TestPollCrashBeforeQuit`: applied but not deleted, then applied again: one mark, then deleted.
  - `TestPollLimits`: 250 messages: the oldest 200 in the first round, the other 50 in the second. With 2,100 foreign messages before one report, the report is applied in the second round. New junk arriving every round doesn't delay it further.
  - `TestPollReportBeforeToken`, on the injected clock: a report without its token: kept at 0 and 9 minutes; the token is committed; at 10 minutes applied and deleted. Without a token: deleted at 10 minutes, after exactly two reads.
  - `TestPollForeignCount`: 3 foreign messages, rounds over 2 hours: the count is logged at most once an hour, without addresses or subjects. Past the 100,000 limit (injected as 5) the round stops and says so.
  - `TestPollBackoff`: failures give waits of 1, 2, 4, 8, 15 and 15 minutes on the injected clock.
  - `TestBounceConfig…`: each half alone, a bad URL, a missing password; `TestBounceConfigErrorsHideValues`; `TestBounceLogsHoldNoSecrets`.
- [x] **Step 2:** Run `go test -p 2 ./internal/mail/... ./internal/platform ./cmd/salescompel -run 'POP3|Poll|BounceConfig|BounceLogs' -count=1`. Expected: FAIL. **Step 3:** Implement and remove Task 5's refusal.
- [x] **Step 4:** Tests pass; the checks. Commit `mail: poll a mailbox for bounces`.

### Task 9: The daily list email limit

**Files:**
- Create: `internal/platform/mass_email_usage.go`, `mass_email_usage_test.go`
- Modify: `internal/platform/http_limits.go`, `limits_defaults.go`, `http_limits_test.go:65` (decision 5: exactly 5,000), `internal/metadata/org.go`, `cmd/salescompel/admin.go`, the limits text in `api/candidate-openapi.yaml`

**Behaviour:** D80-18. `reserveMassEmails(ctx, tx, tenant, n, now) (bool, error)` is one upsert like `reserveEmails`, but in the **caller's** transaction, so a rollback gives the charge back. A new day's row is written with `used` 0. `refundMassEmails` takes the charged day, not today.

- [x] **Step 1:** Failing tests:
  - `/limits` `MassEmail`: Max 5000 and Remaining 5000; after reserving 3, 4997; `SingleEmail` unchanged by it, and the reverse.
  - `SALESCOMPEL_DAILY_MASS_EMAILS=10 … org set`: 10 fit, the 11th is refused and `mass_used` stays 10; `default` goes back to 5000.
  - `TestMassEmailConcurrentReserve`: maximum 10, two transactions of 6: exactly one succeeds, `mass_used` 6.
  - A rollback leaves 0. A refund after midnight lowers yesterday's row, never below 0.
- [x] **Step 2:** Run `go test -p 2 ./internal/platform ./cmd/salescompel -run 'MassEmail|Limits|OrgSet' -count=1`. Expected: FAIL. **Step 3:** Implement.
- [x] **Step 4:** Tests pass; the checks. Commit `platform: count list email against its own daily limit`.

### Task 10: Create and read list emails

**Files:**
- Create: `internal/platform/list_email.go`, `list_email_eligibility.go`, `http_list_emails.go`, `list_email_test.go`
- Modify: `internal/platform/http_setup_routes.go`, `api/candidate-openapi.yaml`, the Node operation list and `candidate-openapi-inventory-plan80.ts`

**Behaviour:** D80-16, D80-17, D80-18, D80-20, D80-21.
- `POST` order: email on, access level, permission, body, template (as the sender; Classic text, HTML or custom), people, store, charge. The rows and the charge are one transaction; the charge is its last write, because it locks the day's usage row that single email shares until the commit (Task 9 review). A list whose people are all skipped is stored, charged 0 and is `Sent` with 0 sent.
- `requestId` is 8 to 64 characters of `[A-Za-z0-9-]`. A race of two equal requests ends at the unique key; the loser reads the winner's list.
- `GET candidate/listEmails` returns the newest 50. There is no paging; older lists are reached by ID.

- [x] **Step 1:** Failing tests:
  - 3 good people, 1 opted out, 1 bounced, 1 without an address, 1 unknown ID: 201, 3 `pending`, 4 `skipped` with their reasons, `mass_used` 3.
  - `TestListEmailHiddenRecipient`: a private record, another tenant's ID and a random ID give the same reason. `TestListEmailHiddenBounce`: a sender without read access to `EmailBouncedDate` gets `not-eligible`, not `bounced`. (An opt-out can't be hidden by field, G80-23.)
  - 201 IDs, 0 IDs, an Account ID, `object` Account, a Lightning template: 400 and nothing stored. The same ID in 15 and 18 characters: one row.
  - Two eligible people with 1 left of the limit: refused with `MASS_MAIL_LIMIT_EXCEEDED`, no rows, usage unchanged.
  - `TestListEmailSameRequest`: twice in turn and twice at once give one list, one charge and the same ID; with other people 400.
  - Level `system` or no Send Email permission: refused. Another user's `GET` 404, an administrator's 200, no address in the answer. Of 51 lists the overview shows the newest 50.
- [x] **Step 2:** Run `go test -p 2 ./internal/platform ./api -run 'ListEmail|OpenAPI' -count=1`. Expected: FAIL. **Step 3:** Implement.
- [x] **Step 4:** Tests pass, also the Node contract tests; the checks. Commit `platform: create and read list emails`.

### Task 11: Prepare and deliver list emails

**Files:**
- Create: `internal/platform/list_email_worker.go`, `list_email_worker_test.go`; `internal/mail/outbox/list.go`, `list_test.go`
- Modify: `internal/mail/outbox/worker.go`, `internal/platform/mail_worker.go`, `cmd/salescompel/serve.go`

**Behaviour:** D80-17's second and third check, D80-19, D80-20, D80-22.
- Each mail worker also prepares: one person per turn, tenants in turn, the row locked with `FOR UPDATE SKIP LOCKED`. The transaction runs as the sender through `Store.within`, so an inactive user or a removed permission is noticed; the rest of that list is then `skipped` with `sender` and refunded. A person refused by the access level ends as `failed` with `access-level`, refunded if it wasn't queued yet.
- Only rows whose `due_at` has come are prepared, earliest first. A failed preparation rolls back; a transaction of its own counts the attempt and sets `due_at` 1, 5, 15 or 40 minutes ahead. The fifth failure ends as `failed` with `error`, refunded. If that second transaction fails too, nothing is counted and the worker waits as after any other database error. Other people go on meanwhile.
- Delivery: the existing claim, with `list` rows after all other due rows. Before a `list` send one short transaction authorizes, reads opt-out, bounce and existence again, mints the return address and sets `handed_at` (Task 3).
- Results set the recipient's row in the same transaction as the outbox row. In `claim`, an expired lease on a `list` row with `handed_at` ends as `unknown`. One without it is taken again, counting the attempt as today; when it was the last, it is `failed`, because nothing was handed over.
- A certain failure clears `handed_at` when it sets the row back to `pending`, also on shutdown; an uncertain one is `unknown`. If the result can't be stored, the mark stays and the lease ends as `unknown`.
- Terminal results are logged by list ID and category. They don't go to the flow run log.

- [x] **Step 1:** Failing tests:
  - `TestListEmailOneRecipientEach`: 3 people, 3 messages, each with one `RCPT`, one `To`, no `Cc` or `Bcc`, its own merged first name, its own `EmailMessage` and its own return address; the list is `Sent`.
  - `TestListEmailTwoWorkers`: 20 people, two workers: 20 messages with 20 different addresses.
  - `TestListEmailPrepareRollback`: a failure after the log insert leaves no `EmailMessage`, no outbox row and status `pending`; the fifth gives `failed` and a refund of 1 to the charged day.
  - `TestListEmailShortOutage`: preparation fails at 0 and 1 minutes and works from minute 2: not taken before its `due_at`, queued at minute 6, one message, no refund. Another person of the list, prepared between the failures, isn't delayed.
  - Opted out after `POST`: `skipped`, refund 1. Opted out after queuing: `skipped`, no message, no refund.
  - Level lowered between the two people of a list: the first `sent`, the second `failed`, and it stays so after raising the level.
  - Certain failure `451`: retried at 1, 5, 15 and 40 minutes on the test clock, then `failed`; the other people of the list each have one message.
  - `TestListLeaseExpiredBeforeHandover`: the worker stops after `claim`, before the authorizing transaction commits: the message is sent once after the lease expired, never `unknown`. The same when reading the level fails once with a database error.
  - After a certain failure and a retry, a worker that stops before the second handover isn't `unknown` either: the old mark is gone.
  - Exact numbers of complete messages in the sink, after a restart and a day on the test clock:

    | Test and case | Messages | Status |
    |---|---|---|
    | `TestListUncertainIsUnknown`: no reply after the final dot | 1 | `unknown` |
    | `TestListLeaseExpiredIsUnknown`: stopped after `handed_at`, before connecting | 0 | `unknown` |
    | `TestListLeaseExpiredIsUnknown`: stopped after the server accepted, before the result was stored | 1 | `unknown` |
    | `TestListShutdownIsNotResent`: shutdown before the final dot | 1, sent after the restart | `sent` |
    | `TestListShutdownIsNotResent`: shutdown after the final dot, before the reply | 1 | `unknown` |

  - The first case for kind `action` gives 2 messages and the third 2 as well, as today.
  - `TestListMailWaitsForOtherMail`: one flow message due later than 5 list messages goes first.
- [x] **Step 2:** Run `go test -p 2 ./internal/mail/outbox ./internal/platform -run 'List' -count=1`. Expected: FAIL. **Step 3:** Implement.
- [x] **Step 4:** Tests pass, and the whole `internal/mail/outbox` package with its assertions unchanged; the checks. Commit `mail: send list emails at most once per person`.

### Task 12: Setup page and bounce warning

**Files:**
- Create: `web/src/setup/EmailDeliverability.vue`, `email-deliverability-api.ts`; `web/src/records/bounce-state.ts`; `web/test/email-deliverability.test.ts`, `email-bounce.test.ts`
- Modify: `web/src/setup/SetupHome.vue`, `web/src/app/routes.ts`, `web/src/router.ts`, `web/src/api.ts:200` (error list), `web/src/records/EmailDialog.vue` (94), `ActivityLists.vue` (74), `RecordView.vue` (84), `form-state.ts` (181), the five locale files

**Behaviour:** D80-06, D80-12.
- The page explains the three levels in our words, shows whether a bounce mailbox is set up, and saves in a modal as `FlowErrorEmail.vue` does. Lowering the level says that waiting mail won't be sent.
- `bounce-state.ts` decides from the record's Email and bounce fields and **all** recipients: the parsed `To`, `Cc` and `Bcc`, compared without regard to case, and `fixedRecipient` (`EmailDialog.vue:29`), the Email the server adds for a template. The warning shows and Send is off while the bounced address is among them. Taking it out of `To` isn't enough while a template is chosen; the text then says that the template adds it. "The address is correct" blanks both fields and then allows sending. A user who can't edit the fields sees the warning and can't confirm.
- The record form adds the two blanked fields only when Email changed and describe says both can be updated.
- The reason is shown as text in `<bdi>`, never as HTML. The warning has `role="alert"` and doesn't rely on colour.

- [x] **Step 1:** Failing tests: load, save and refusal of the page; a warning when the bounced address is in `To`, in `Cc`, in `Bcc`, and in other letter case, and none for another address; with a template chosen and `To` emptied or changed, the warning stays and Send is off, and removing the template ends both; Send disabled until confirmed; the `PATCH` body is exactly the two nulls; a changed Email adds them, an unchanged one doesn't, and neither does a user without edit access; a reason with `<img>` shows as text; every new key exists in all five locales.
- [x] **Step 2:** `npm test` in `web/`. Expected: FAIL. **Step 3:** Implement. **Step 4:** `npm test` and `npm run build` pass; the checks. Commit `web: email access level page and bounce warning`.

### Task 13: List email in the app

**Files:**
- Create: `web/src/records/ListEmailDialog.vue`, `list-email-state.ts`, `list-selection.ts`, `ListEmails.vue`, `ListEmailDetail.vue`; `web/test/list-email.test.ts`
- Modify: `web/src/records/ObjectListView.vue` (128), `web/src/app/routes.ts`, `web/src/router.ts`, `web/src/api.ts:200`, the five locale files

**Behaviour:** D80-16, D80-20.
- Contact and Lead lists get a checkbox per row, one for the loaded rows and a counter, only when the user may send. The selection stays while more rows load and is cleared when the view or object changes. At 200 no more can be chosen.
- The dialog reuses `EmailTemplatePicker.vue`. It makes the `requestId` when it opens and keeps it for a retry after an error, so a lost answer can't create a second list. It says how many are chosen, and afterwards how many will be sent and how many were skipped, by reason.
- `/list-emails` shows the user's newest 50 lists, without paging; a detail opens as a full modal with one status per person and a refresh button. `unknown` is explained: the message may have arrived and isn't sent again.

- [x] **Step 1:** Failing tests: selection rules with 200 and 201; no checkboxes on Account or without permission; the `POST` body; the same `requestId` after an error and a new one after reopening; labels for each state and reason; keyboard use and names of the checkboxes; locale keys.
- [x] **Step 2:** `npm test`. Expected: FAIL. **Step 3:** Implement. **Step 4:** `npm test` and `npm run build` pass; the checks. Commit `web: send a template to people chosen in a list`.

### Task 14: Client and browser coverage

**Files:**
- Create: `compat/clients/node/src/pop3-stub.ts`, `candidate-email-deliverability-steps.ts`; `compat/clients/node/test/pop3-stub.test.ts`, `candidate-email-deliverability-steps.test.ts`; `web/test/email-deliverability.spec.ts`
- Modify: `compat/clients/node/src/candidate-acceptance-service.ts` (stub beside the SMTP sink at `:130-147`, its variables in `startCandidate`), `candidate-email.ts` (calls the steps at the end, as `:356` does for templates), `candidate-acceptance-contract.ts:138-143` and its test, `candidate-acceptance-browser-coverage.ts:15-17`, `compat/clients/python/probe.py`

With a bounce address set, tracked mail in the run has a tokened envelope sender. The two existing assertions on the envelope sender (`candidate-email.ts:230`, `web/test/email.spec.ts:50`) are on messages with several recipients, which aren't tracked, so both stay as they are.

- [x] **Step 1:** Steps with an unmodified JSforce connection, names unique to the run:
  - `email-deliverability/level`: set `system` through the endpoint; `emailSimple` returns `NO_MASS_MAIL_PERMISSION` and the sink gets nothing; back to `all` in cleanup, also after a failure.
  - `email-deliverability/bounce`: send to a Contact, put a `5.1.1` report for the sink's envelope sender into the stub, wait until JSforce reads `EmailBouncedDate`; `EmailMessage.IsBounced` is true; blank the two fields.
  - `list-email/send`: three Contacts and one opted out: three sink messages with one recipient each, statuses as expected, and `limits` `MassEmail` lower by 3.
- [x] **Step 2:** Python: simple-salesforce writes `HasOptedOutOfEmail` and reads it and `EmailBouncedDate`.
- [x] **Step 3:** Playwright, `en_US` and `iw`: lower and raise the level in Setup; see the warning on a bounced Contact and confirm the address; choose two Contacts, send, and see both as sent. Tests that lower the level restore it and don't run beside other email tests.
- [x] **Step 4:** `npm run typecheck`, `npm run format:check`, and the new tests with the contract test. Waits use the run's usual long deadlines. Commit `compat: deliverability, bounce and list email coverage`.

### Task 15: Documentation and final review

**Files:**
- `docs/compat/plan-80-email-deliverability.md`: final decisions, changes met while building, the list of tests
- `docs/compat/plan-52-activity-email.md` (G52-03, G52-09) and `docs/compatibility.md:48-50`: what now works, and G80-05, 06, 11, 12, 13, 19, 20, 21 and 22 as gaps
- `docs/deployment.md`, after "Mail workers": access level and test copies, the bounce mailbox (dedicated, `name+tag`, what is deleted, emptying foreign mail, a test message first), relays that rewrite or restrict the envelope sender, a bounce domain that aligns for SPF and DMARC or an aligned DKIM signature, list email retries and `unknown`, all new variables
- `docs/paths/README.md`; `openspec/changes/plan-80-email-deliverability/tasks.md`

- [x] **Step 1:** Update the docs. Say plainly that restoring production data into a test server sends real mail unless the level is lowered first.
- [x] **Step 2:** Whole-branch review by area (migration and records; gate, queue and list email; bounce input; web, clients and docs), each reviewer with "Security analysis and Review Focus". Fix what must be fixed.
- [x] **Step 3:** All checks, then `npm --prefix compat/clients/node run check`. Commit `docs(plan-80): record, deployment and compatibility pages`. The pull request says `Closes #142`; Actions runs the acceptance.
