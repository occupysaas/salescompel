# Change: plan-80-email-deliverability

## Why

An org can't control whether SalesCompel sends mail at all, so a test copy of production data would mail real customers. Nobody sees which addresses bounce: `IsBounced` is stored and never set (G52-03). One message can't be sent to a list of people.

## What Changes

- **Access level.** Add an org setting with three levels: no access, system email only, all email. One gate checks it for every message, when it is queued and again when it is delivered. A missing or unknown level refuses. Existing and new tenants get "all email", so an upgrade changes nothing that is sent.
- **Bounces.** Send tracked mail from a one-time return address and poll a mailbox over POP3 for delivery reports. A bounce sets `IsBounced` on the logged email; a permanent one also sets `EmailBouncedDate` and `EmailBouncedReason` on the Contact or Lead. Without a configured mailbox nothing changes.
- **Person fields.** Add `HasOptedOutOfEmail`, `EmailBouncedDate` and `EmailBouncedReason` to Contact and Lead. On Lead the two bounce fields can be updated but not set on create.
- **List email.** Send one Classic template to up to 200 Contacts or Leads: one merged and logged message per person, a daily limit of its own (`MassEmail`), retries that never send twice, and a status per person.
- **App.** Add a Setup page for the level, a warning before mail goes to a bounced address, and row selection with a list email dialog in Contact and Lead lists.

The [compatibility record](../../../docs/compat/plan-80-email-deliverability.md) holds the sources, decisions D80-01…22 and gaps G80-01…25, and says which are documented and which assumed. The [implementation plan](../../../docs/superpowers/plans/2026-12-21-plan-80-email-deliverability.md) holds the design. Decided on 2026-12-21: `HasOptedOutOfEmail` is added although the brief doesn't name it, and two existing tests change what they expect, each keeping an exact assertion.

## Capabilities

### New Capabilities

- `email-deliverability` decides whether a message may leave, and records which addresses and emails bounced.
- `list-email` sends one template to many Contacts or Leads, at most once each, within a daily limit.

## Impact

- **Storage:** a migration (`email_settings`, `email_bounce_tokens`, `list_emails`, `list_email_recipients`, columns on the outbox, the usage and settings tables, Contact and Lead).
- **Sending:** new packages `internal/mail/gate`, `internal/mail/bounce` and `internal/mail/pop3`; changes in `internal/mail`, the outbox worker, `emailSimple`, flow email and flow error email.
- **Records:** a system write for bounce marks and for the opt-out on lead conversion.
- **API:** `candidate/emailDeliverability` and `candidate/listEmails`; `/limits` reports the tenant's `MassEmail` maximum instead of 10.
- **Operators:** `SALESCOMPEL_BOUNCE_ADDRESS`, `SALESCOMPEL_BOUNCE_MAILBOX_URL`, `SALESCOMPEL_BOUNCE_MAILBOX_PASSWORD` for the server; `SALESCOMPEL_EMAIL_ACCESS`, `SALESCOMPEL_DAILY_MASS_EMAILS` for `org set`.
- **Also:** the web app, five locales, client coverage, the deployment and compatibility pages.

Out of scope:
- Open and click tracking, unsubscribe pages, campaigns of emails.
- `ListEmail` objects, whole list views or campaigns as recipients, scheduling, cancelling, attachments, paging in the overview.
- Bounces of flow email and of messages with several recipients; a bounce setting per org.
- IMAP, a bounce webhook, an own mail listener, OAuth sign-in to the mailbox.
- A separate permission for list email.
