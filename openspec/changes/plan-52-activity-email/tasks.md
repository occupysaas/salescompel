# Tasks: plan-52-activity-email

See the [implementation plan](../../../docs/superpowers/plans/2026-12-14-plan-52-activity-email.md).

- [ ] Observe the reference org, write the compatibility record and this change.
- [ ] Add the `internal/mail` package with the SMTP, disabled and test-sink senders.
- [ ] Add the `EmailMessage` and `EmailMessageRelation` catalog objects and the migration.
- [ ] Add the Send Email permission and the daily single-email allowance.
- [ ] Serve the `emailSimple` describe routes and validate its inputs.
- [ ] Send and log email in one transaction.
- [ ] Write `EmailMessage` over REST with the draft rule and its delete cascades.
- [ ] Add the Email action and compose dialog to record pages.
- [ ] Update the candidate API description.
- [ ] Add the acceptance journeys, finish the record and close the change.
