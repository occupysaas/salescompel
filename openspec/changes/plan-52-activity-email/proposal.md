# Change: plan-52-activity-email

## Why

A salesperson who writes to a contact expects the email to leave the system and to show up in Activity History. Integrations that call the Salesforce `emailSimple` action expect the same. Today SalesCompel has no way to send mail, and later plans (Flow's Send Email action, workflow email alerts) need a shared sender.

## What Changes

Add a pluggable mail transport (SMTP first, off by default, configured per deployment) and the `emailSimple` standard action with its two describe routes. With `logEmailOnSend`, the action stores an `EmailMessage`, its `EmailMessageRelation` rows and a completed email Task in one transaction with the send. Add the `EmailMessage` and `EmailMessageRelation` objects, a Send Email system permission, a daily single-email allowance reported in `/limits`, and an Email action with a compose dialog on record pages. The [compatibility record](../../../docs/compat/plan-52-activity-email.md) holds the observed behavior, decisions D52-01… and gaps G52-01….

## Capabilities

### New Capabilities

- `activity-email` sends email from the REST action and the app, logs it as an `EmailMessage` and a Task, and limits it by permission and a daily allowance.

## Impact

Adds a migration (`email_messages`, `email_message_relations`, the permission column and the daily allowance column), the `internal/mail` package, catalog objects, the action routes in `internal/platform` and `internal/records`, delete cascades for email Tasks, a candidate API description update, and an Email action and dialog in the web app. Templates, attachments, other sender types, threading tokens, bounce and open tracking, queued delivery, mass email and SOAP `sendEmail` stay out of scope.
