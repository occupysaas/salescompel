# Tasks: plan-52-activity-email

See the [implementation plan](../../../docs/superpowers/plans/2026-12-14-plan-52-activity-email.md).

- [x] Observe the reference org, write the compatibility record and this change.
- [x] Add the `internal/mail` package with the SMTP, disabled and test-sink senders.
- [x] Add the `EmailMessage` and `EmailMessageRelation` catalog objects and the migration.
- [x] Add the Send Email permission and the daily single-email allowance.
- [x] Serve the `emailSimple` describe routes and validate its inputs.
- [x] Send and log email in one transaction.
- [x] Write `EmailMessage` over REST with the draft rule and its delete cascades.
- [x] Add the Email action and compose dialog to record pages.
- [x] Update the candidate API description.
- [x] Add the acceptance journeys, finish the record and close the change.
